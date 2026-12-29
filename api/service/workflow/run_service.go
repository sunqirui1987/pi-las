// 本文件管理运行权限、输入预检与控制台状态视图。
package workflow

import (
	"context"
	"encoding/json"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

const (
	runPending   = "PENDING"
	runRunning   = "RUNNING"
	runCompleted = "COMPLETED"
	runFailed    = "FAILED"
	runLifetime  = time.Hour
)

// RunScope 将运行查询限制到工作台、流程和原发起者。
type RunScope struct {
	Workspace string
	Workflow  string
	Subject   string
	ID        string
}

// RunRepository 管理编排事务和已提交的检查点。
type RunRepository interface {
	// Create 在受理事务内按定义修订固定快照，并提交运行及步骤。
	Create(ctx context.Context, row *entity.WorkflowRun, revision int, steps []entity.WorkflowRunStep) error
	// List 按发起人范围列出最近运行。
	List(context.Context, RunScope) ([]entity.WorkflowRun, error)
	// LatestStatuses 为指定工作台和发起人返回每个可见流程的最近运行状态。
	LatestStatuses(ctx context.Context, workspace, subject string, workflows []string) (map[string]string, error)
	// Get 在一致快照内读取指定运行及步骤。
	Get(context.Context, RunScope) (entity.WorkflowRun, []entity.WorkflowRunStep, error)
	// Work 读取后台当前运行的已持久化步骤。
	Work(context.Context, entity.WorkflowRun) ([]entity.WorkflowRunStep, error)
	// Advance 持有效租约推进，并与内部任务、结果登记共享原子事务。
	Advance(context.Context, entity.WorkflowRun, func(context.Context, *entity.WorkflowRun) error) error
	// UpdateStep 在 Advance 事务内保存单步检查点。
	UpdateStep(context.Context, entity.WorkflowRunStep, string) error
}

// RunAccounts 用原发起人身份复核工作台权限。
type RunAccounts interface {
	// ResolveWorkspace 返回当前可用的账号身份。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// RunOperatorTasks 只允许编排受理和读取内部算子子任务。
type RunOperatorTasks interface {
	// SubmitWorkflow 受理一条工作流步骤的子任务。
	SubmitWorkflow(context.Context, operatortask.TaskSubmit, string) (operatortask.TaskReceipt, error)
	// PollWorkflow 查询原来受理的子任务回执。
	PollWorkflow(context.Context, operatortask.TaskPoll) (operatortask.TaskReceipt, error)
}

// RunService 编排已有算子任务，不直接调用模型。
type RunService struct {
	flows    *Service
	datasets *dataset.DatasetService
	accounts RunAccounts
	repo     RunRepository
	tasks    RunOperatorTasks
}

// NewRunService 注入编排依赖，不启动后台循环。
func NewRunService(flows *Service, datasets *dataset.DatasetService, accounts RunAccounts, repo RunRepository, tasks RunOperatorTasks) *RunService {
	return &RunService{flows: flows, datasets: datasets, accounts: accounts, repo: repo, tasks: tasks}
}

// RunRequest 使用最后保存的工作流修订和一个已登记数据集。
type RunRequest struct {
	Revision  int    `json:"revision"`
	DatasetID string `json:"dataset_id"`
}

// RunView 向原发起人公开状态及成功后的共享结果编号。
type RunView struct {
	ID        string        `json:"run_id"`
	Version   int           `json:"version"`
	InputID   string        `json:"input_dataset_id"`
	ResultID  string        `json:"result_dataset_id,omitempty"`
	Status    string        `json:"status"`
	Code      string        `json:"code,omitempty"`
	StartedAt time.Time     `json:"started_at"`
	EndedAt   *time.Time    `json:"ended_at,omitempty"`
	Steps     []RunStepView `json:"steps,omitempty"`
}

// RunStepView 不暴露任务输入、输出及私有检查点。
type RunStepView struct {
	Position   int    `json:"position"`
	Episode    int64  `json:"episode"`
	NodeID     string `json:"node_id"`
	NodeName   string `json:"node_name"`
	OperatorID string `json:"operator_id"`
	Status     string `json:"status"`
	Code       string `json:"code,omitempty"`
}

// PreparedRun 传递已固定的录制清单与有界步骤，只由服务端生成。
type PreparedRun struct {
	scope    RunScope
	request  RunRequest
	snapshot dataset.ResultSnapshot
	steps    []entity.WorkflowRunStep
}

// Prepare 在事务外读取输入录制并校验定义修订与预算。
func (s *RunService) Prepare(ctx context.Context, id string, input RunRequest) (PreparedRun, error) {
	scope, err := scopeForRun(ctx, id, "")
	if err != nil {
		return PreparedRun{}, err
	}
	if input.Revision <= 0 {
		return PreparedRun{}, domain.Problem("INVALID_INPUT", "revision", "请先保存工作流")
	}
	if input.DatasetID == "" || len(input.DatasetID) > 128 {
		return PreparedRun{}, domain.Problem("INVALID_INPUT", "dataset_id", "请选择输入数据集")
	}
	definition, err := s.flows.Get(ctx, id)
	if err != nil {
		return PreparedRun{}, err
	}
	if definition.Revision != input.Revision {
		return PreparedRun{}, definitionConflict()
	}
	plan, err := s.flows.plan(ctx, definition.Graph, true)
	if err != nil {
		return PreparedRun{}, err
	}
	snapshot, err := s.datasets.CaptureWorkflowInput(ctx, input.DatasetID)
	if err != nil {
		return PreparedRun{}, err
	}
	steps, err := compileSteps(plan, snapshot)
	if err != nil {
		return PreparedRun{}, err
	}
	return PreparedRun{scope: scope, request: input, snapshot: snapshot, steps: steps}, nil
}

// Submit 复核预检身份和录制绑定，在回执事务内保存运行与步骤。
func (s *RunService) Submit(ctx context.Context, input PreparedRun, requestID string) (RunView, error) {
	scope, err := scopeForRun(ctx, input.scope.Workflow, "")
	if err != nil {
		return RunView{}, err
	}
	// 直连流程不生成算子步骤，但仍须持有服务端预检固定的录制。
	if scope != input.scope || len(input.snapshot.Samples) == 0 {
		return RunView{}, domain.Problem("FORBIDDEN", "", "运行预检不适用于当前请求")
	}
	if err := s.datasets.CheckWorkflowBinding(ctx, input.request.DatasetID, input.snapshot); err != nil {
		return RunView{}, err
	}
	payload, err := json.Marshal(input.snapshot)
	if err != nil {
		return RunView{}, err
	}
	now := time.Now().UTC()
	row := entity.WorkflowRun{WorkspaceID: scope.Workspace, ID: domain.ID("run_"), WorkflowID: scope.Workflow,
		Subject: scope.Subject, InputID: input.request.DatasetID, Snapshot: payload,
		RequestID: requestID, Status: runPending, StartedAt: now, NextAt: now, DeadlineAt: now.Add(runLifetime)}
	for i := range input.steps {
		input.steps[i].WorkspaceID = scope.Workspace
		input.steps[i].RunID = row.ID
	}
	if err := s.repo.Create(ctx, &row, input.request.Revision, input.steps); err != nil {
		return RunView{}, err
	}
	return runView(row, nil), nil
}

// List 返回原发起人在指定流程中的最近运行。
func (s *RunService) List(ctx context.Context, id string) ([]RunView, error) {
	scope, err := scopeForRun(ctx, id, "")
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.List(ctx, scope)
	if err != nil {
		return nil, err
	}
	views := make([]RunView, 0, len(rows))
	for _, row := range rows {
		views = append(views, runView(row, nil))
	}
	return views, nil
}

// Get 返回原发起人的运行回执及步骤状态。
func (s *RunService) Get(ctx context.Context, workflow, id string) (RunView, error) {
	scope, err := scopeForRun(ctx, workflow, id)
	if err != nil {
		return RunView{}, err
	}
	row, steps, err := s.repo.Get(ctx, scope)
	if err != nil {
		return RunView{}, err
	}
	return runView(row, steps), nil
}

// scopeForRun 只接受共享控制台身份，不使用工作流创建人代理。
func scopeForRun(ctx context.Context, workflow, id string) (RunScope, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return RunScope{}, err
	}
	if actor.Kind != auth.ConsoleSession || actor.WorkspaceID != domain.WorkspaceID || actor.Subject == "" {
		return RunScope{}, domain.Problem("FORBIDDEN", "", "只有共享工作台成员可发起或查看工作流运行")
	}
	return RunScope{Workspace: actor.WorkspaceID, Workflow: workflow, Subject: actor.Subject, ID: id}, nil
}

// runView 从回执中排除原录制和内部任务正文。
func runView(row entity.WorkflowRun, steps []entity.WorkflowRunStep) RunView {
	view := RunView{ID: row.ID, Version: row.ReleaseVersion, InputID: row.InputID, ResultID: row.ResultID,
		Status: row.Status, Code: row.Code, StartedAt: row.StartedAt, EndedAt: row.EndedAt}
	for _, step := range steps {
		view.Steps = append(view.Steps, RunStepView{Position: step.Position, Episode: step.Episode, NodeID: step.NodeID,
			NodeName: step.NodeName, OperatorID: step.OperatorID, Status: step.Status, Code: step.Code})
	}
	return view
}
