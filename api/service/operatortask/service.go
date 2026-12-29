// Package operatortask 受理算子任务并维护授权、资格和可恢复回执。
package operatortask

import (
	"context"
	"encoding/json"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// Purpose 隔离同一算子在客户、工作台、资格测试和编排入口的任务回执。
type Purpose string

const (
	// ClientTask 接受客户服务令牌。
	ClientTask Purpose = "client"
	// ConsoleTask 接受共享工作台账号。
	ConsoleTask Purpose = "console"
	// TestTask 只接受发起管理员。
	TestTask Purpose = "test"
	// WorkflowTask 隔离流程内部任务，不能通过独立算子接口读取。
	WorkflowTask Purpose = "workflow"
)

const (
	taskPending   = "PENDING"
	taskRunning   = "RUNNING"
	taskCompleted = "COMPLETED"
	taskFailed    = "FAILED"
	taskTimeout   = "TIMEOUT"
)

// TaskRepository 持久化任务、作用域及派发检查点。
type TaskRepository interface {
	// Create 在幂等受理事务中保存任务。
	Create(context.Context, entity.OperatorTask) error
	// Find 在原身份、用途和算子范围内查回执。
	Find(context.Context, TaskScope) (entity.OperatorTask, error)
	// MarkTaskDispatch 原子校验连接修订并提交单次派发检查点。
	MarkTaskDispatch(context.Context, entity.OperatorTask, func(context.Context) error) error
	// WorkflowParent 按任务、算子、工作台和发起人定位运行中的步骤。
	WorkflowParent(context.Context, entity.OperatorTask, bool) (entity.WorkflowRun, entity.WorkflowRunStep, error)
	// SchedulePoll 保存上游编号和下次查询时间，并立即归还租约。
	SchedulePoll(context.Context, entity.OperatorTask, string, time.Duration) error
	// Settle 校验未失效的租约，并在同一事务提交结果及资格验证。
	Settle(context.Context, entity.OperatorTask, func(context.Context) error) error
}

// TaskAccounts 验证已受理任务的操作账号仍有资格。
type TaskAccounts interface {
	// ResolveWorkspace 重新读取当前账号和工作空间授权。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// TaskTokens 验证已受理任务的客户令牌未撤销或失效。
type TaskTokens interface {
	// ResolveToken 以安全令牌编号重新读取授权。
	ResolveToken(context.Context, string, string) (auth.Identity, error)
}

// TaskService 按用途管理独立调用和工作节点内部任务的受理、访问与后台状态。
type TaskService struct {
	datasets     *dataset.DatasetService
	catalog      *operator.TaskCatalog
	verification VerificationStore
	repository   TaskRepository
	accounts     TaskAccounts
	tokens       TaskTokens
}

// NewTaskService 注入准备好的依赖，不启动后台执行。
func NewTaskService(catalog *operator.TaskCatalog, verification VerificationStore, repository TaskRepository, accounts TaskAccounts, tokens TaskTokens, datasets *dataset.DatasetService) *TaskService {
	return &TaskService{datasets: datasets, catalog: catalog, verification: verification, repository: repository, accounts: accounts, tokens: tokens}
}

// TaskRef 是所有请求必须显式指定的算子 ID。
type TaskRef struct {
	OperatorID string `json:"operator_id"`
}

// TaskSubmit 是带自定义 JSON 数据的统一受理包络。
type TaskSubmit struct {
	Episode *EpisodeCall `json:"-"`
	TaskRef
	Data            json.RawMessage `json:"data"`
	ConfirmExternal bool            `json:"confirm_external,omitempty"`
}

// TaskPoll 只定位已提交任务，不接受业务数据。
type TaskPoll struct {
	TaskRef
	ID string `json:"task_id"`
}

// TaskScope 保证查询匹配完整授权边界。
type TaskScope struct {
	TaskPoll
	Workspace string
	Subject   string
	Purpose   Purpose
}

// TaskReceipt 只为成功终态呈现经实现验证的原始 JSON。
type TaskReceipt struct {
	Metadata TaskMetadata    `json:"metadata"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// TaskMetadata 描述任务状态及可公开的时间和故障码。
type TaskMetadata struct {
	ID          string     `json:"task_id"`
	Status      string     `json:"task_status"`
	Code        string     `json:"business_code"`
	Message     string     `json:"error_msg"`
	SubmittedAt time.Time  `json:"submit_time"`
	EndedAt     *time.Time `json:"end_time,omitempty"`
}

// AuthorizeTask 只信任由认证中间件或后台授权解析绑定的身份。
func AuthorizeTask(ctx context.Context, purpose Purpose) (auth.Identity, error) {
	if purpose == ClientTask {
		return authz.Require(ctx, authz.ExecuteClient)
	}
	actor, err := authz.Require(ctx, authz.ReadOperator)
	if err != nil {
		return auth.Identity{}, err
	}
	if purpose == WorkflowTask && actor.Kind == auth.ConsoleSession {
		return authz.Require(ctx, authz.ManageWorkflow)
	}
	if actor.Kind != auth.ConsoleSession || (purpose != ConsoleTask && (purpose != TestTask || actor.Role != "platform_admin")) {
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "没有权限访问此算子任务")
	}
	return actor, nil
}

// Submit 校验算子、权限、外发确认及自定义输入，在调用者的幂等事务内入队。
func (s *TaskService) Submit(ctx context.Context, purpose Purpose, request TaskSubmit, requestID string) (TaskReceipt, error) {
	actor, err := AuthorizeTask(ctx, purpose)
	if err != nil {
		return TaskReceipt{}, err
	}
	entry, err := s.catalog.Lookup(ctx, actor.WorkspaceID, request.OperatorID)
	if err != nil {
		return TaskReceipt{}, err
	}
	if purpose == WorkflowTask && request.Episode == nil {
		return TaskReceipt{}, domain.Problem("NO_ALLOWED_ROUTE", "operator_id", "缺少工作流步骤的输入映射")
	}
	if err := validateTaskInput(entry.Definition, request.Data, "data"); err != nil {
		return TaskReceipt{}, err
	}
	if purpose == TestTask && entry.Definition.ExternalData != "" && !request.ConfirmExternal {
		return TaskReceipt{}, domain.Problem("INVALID_INPUT", "confirm_external", "须确认本次样本外发")
	}
	state, err := s.executionBinding(ctx, purpose, actor.WorkspaceID, request.OperatorID, entry.Definition.Dependency)
	if err != nil {
		return TaskReceipt{}, err
	}
	if purpose == WorkflowTask {
		if !request.Episode.Matches(entry.Definition, state.Revision) {
			return TaskReceipt{}, domain.Problem("CONFLICT", "operator_id", "运行依赖已变化，请重新提交")
		}
		err = request.Episode.validateBusinessInput(entry, request.Data)
	} else {
		err = entry.Implementation.ValidateInput(request.Data)
	}
	if err != nil {
		return TaskReceipt{}, err
	}
	now := time.Now().UTC()
	task := entity.OperatorTask{
		WorkspaceID: actor.WorkspaceID, ID: domain.ID("task_"), Subject: actor.Subject, Purpose: string(purpose),
		OperatorID: request.OperatorID, ConnectionRevision: state.Revision, ConfigRevision: entry.Definition.Dependency.ConfigRevision, Input: request.Data,
		RequestID: requestID, Status: taskPending, Code: "0", SubmittedAt: now, NextPollAt: now, DeadlineAt: now.Add(taskLifetime),
	}
	if err := s.repository.Create(ctx, task); err != nil {
		return TaskReceipt{}, err
	}
	return receiptForTask(task), nil
}

// Poll 只读取原发起者的任务，不检查当前模型可用性或发起上游请求。
func (s *TaskService) Poll(ctx context.Context, purpose Purpose, request TaskPoll) (TaskReceipt, error) {
	actor, err := AuthorizeTask(ctx, purpose)
	if err != nil {
		return TaskReceipt{}, err
	}
	if !operator.ValidIdentifier(request.OperatorID) || !operator.ValidIdentifier(request.ID) {
		return TaskReceipt{}, domain.Problem("INVALID_INPUT", "task_id", "请指定任务编号和算子 ID")
	}
	task, err := s.repository.Find(ctx, TaskScope{TaskPoll: request, Workspace: actor.WorkspaceID, Subject: actor.Subject, Purpose: purpose})
	if err != nil {
		return TaskReceipt{}, err
	}
	return receiptForTask(task), nil
}

// validateTaskInput 对独立验证、客户调用和工作流统一校验顶层类型，拒绝隐式转换。
func validateTaskInput(def operator.TaskDefinition, data json.RawMessage, field string) error {
	if err := validateTaskData(data); err != nil {
		return err
	}
	if !def.MatchesInputType(data) {
		return domain.Problem("INVALID_INPUT", field, "输入不符合算子声明的 JSON 类型 "+def.InputType)
	}
	return nil
}

// validateTaskData 允许任意 JSON 值，保留数字和显式 null，不返回样本内容。
func validateTaskData(payload json.RawMessage) error {
	if len(payload) > operator.MaxTaskData || !json.Valid(payload) {
		return domain.Problem("INVALID_INPUT", "data", "必须提供有效 JSON，大小不能超过 512 KiB")
	}
	return nil
}

// receiptForTask 把存储检查点和私有配置留在后台，只返回公共状态及成功结果。
func receiptForTask(task entity.OperatorTask) TaskReceipt {
	receipt := TaskReceipt{Metadata: TaskMetadata{
		ID: task.ID, Status: task.Status, Code: task.Code, Message: task.Message,
		SubmittedAt: task.SubmittedAt, EndedAt: task.EndedAt,
	}}
	if task.Status == taskCompleted {
		receipt.Data = task.Output
	}
	return receipt
}

// SubmitWorkflow 受理仅可在编排内部运行的子任务。
func (s *TaskService) SubmitWorkflow(ctx context.Context, request TaskSubmit, requestID string) (TaskReceipt, error) {
	return s.Submit(ctx, WorkflowTask, request, requestID)
}

// PollWorkflow 只查询原操作人通过编排受理的子任务。
func (s *TaskService) PollWorkflow(ctx context.Context, request TaskPoll) (TaskReceipt, error) {
	return s.Poll(ctx, WorkflowTask, request)
}
