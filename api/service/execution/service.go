// Package execution 受理数据集运行、固定执行计划并恢复已确认的节点结果。
package execution

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

const (
	// WorkflowKind 标记某个已保存工作流版本的整批运行。
	WorkflowKind = "WORKFLOW"
	// OperatorKind 标记客户提交的单算子整批运行。
	OperatorKind = "OPERATOR"
	// TestKind 标记管理员从版本详情发起的代码算子测试。
	TestKind = "TEST"
	// Queued 表示已持久化、尚未领取或派发。
	Queued = "QUEUED"
	// Running 表示运行持有活动租约，或节点已开始处理。
	Running = "RUNNING"
	// Succeeded 表示验证和持久化已完成。
	Succeeded = "SUCCEEDED"
	// Failed 表示运行或已经派发的节点未完成。
	Failed = "FAILED"
	// Skipped 表示依赖未成功，未调用本节点。
	Skipped = "SKIPPED"
)

// ErrLeaseLost 表示此 worker 无权再修改运行或发布结果。
var ErrLeaseLost = errors.New("数据集运行租约已失效")

// Repository 用 PostgreSQL 原子管理领取、节点检查点和发布。
type Repository interface {
	// Enqueue 原子保存运行与完整节点计划，不留下部分节点。
	Enqueue(context.Context, entity.ExecutionRun, []entity.ExecutionStep) error
	// Get 按共享范围和提交方式读取运行与节点；客户调用和独立测试还需匹配发起人。
	Get(context.Context, auth.Identity, Selection, string) (entity.ExecutionRun, []entity.ExecutionStep, []TestEvent, error)
	// History 读取指定共享工作流最近二十条控制台运行。
	History(context.Context, string, string) ([]entity.ExecutionRun, error)
	// Claim 领取排队或租约已过期的运行，按给定时长分配新租约；无可领取任务时返回空。
	Claim(context.Context, time.Duration) (*entity.ExecutionRun, error)
	// Steps 按固定顺序读取已持久化节点及检查点，不从当前草稿重建计划。
	Steps(context.Context, entity.ExecutionRun) ([]entity.ExecutionStep, error)
	// MoveStep 以有效租约和原状态为条件，保存节点开始或已验证产物的检查点。
	MoveStep(context.Context, entity.ExecutionRun, int, string, string, json.RawMessage) error
	// MarkDispatch 在有效租约下记录模型派发边界并复核固定连接修订。
	MarkDispatch(context.Context, entity.ExecutionRun, int, string, *int64) error
	// AppendTestEvent 仅在有效租约下追加独立测试诊断。
	AppendTestEvent(context.Context, entity.ExecutionRun, TestEvent) error
	// LockSource 在完成事务中核对固定源及当前读授权，持锁至事务结束。
	LockSource(context.Context, entity.ExecutionRun) error
	// Finish 持租约提交终态与本地发布回调；租约失效或发布失败时回滚，不在事务内访问外部服务。
	Finish(context.Context, entity.ExecutionRun, json.RawMessage, json.RawMessage, func(context.Context) error) error
}

// Workflows 读取并校验指定版本，不访问草稿。
type Workflows interface {
	// ExecutionChain 校验指定不可变版本并返回线性执行链，拒绝无效端口和固定版本。
	ExecutionChain(context.Context, string, int) ([]workflow.Node, error)
}

// Directory 解析已注册的固定代码版本，并按成功的独立测试启用该版本。
type Directory interface {
	// Invocation 读取共享范围内精确版本和私有调用绑定，不自动回退到其他版本。
	Invocation(context.Context, string, string, string) (operator.Version, operator.InvocationConfig, error)
	// Executor 在 worker 中解析固定版本的执行实现。
	Executor(workspace, id, version string, dependency operator.Dependency) (operator.DatasetOperator, error)
	// CompleteTest 在成功事务中启用本次固定版本和调用修订。
	CompleteTest(context.Context, string, string, string, operator.InvocationConfig) error
}

// Data 解析和校验完整快照、精确结果目标及阶段产物。
type Data interface {
	// Freeze 校验完整输入并构造固定快照，不写入数据库。
	Freeze(context.Context, string) (dataset.Snapshot, error)
	// SaveSnapshot 在运行受理事务中持久化已复核的完整快照。
	SaveSnapshot(context.Context, dataset.Snapshot) error
	// ReadSnapshot 按固定修订读取全部源对象并验证数据包，修订变化时失败。
	ReadSnapshot(context.Context, string) (dataset.Snapshot, dataset.Bundle, error)
	// ReadStaged 按固定目标回读已暂存的尝试产物，校验后才允许恢复执行。
	ReadStaged(context.Context, dataset.RunOutput) (dataset.Snapshot, dataset.Bundle, error)
	// RecheckSource 重新检查输入授权和全部固定修订，不下载对象正文。
	RecheckSource(context.Context, string) error
	// Target 固定共享范围内获准的精确结果目录，后续不能切换目标。
	Target(context.Context, string) (dataset.TargetPin, error)
	// ConfirmTarget 在测试完成事务中持锁复核目标，防止撤销与版本启用竞态。
	ConfirmTarget(context.Context, dataset.TargetPin) error
	// Write 将完整结果写入独立尝试目录，回读并验证结构后返回暂存引用。
	Write(context.Context, dataset.TargetPin, string, string, dataset.Bundle) (dataset.RunOutput, error)
	// Publish 在运行完成事务中复核并锁定原目标，只发布已验证的结果元数据。
	Publish(context.Context, dataset.RunOutput) error
}

// RunTargets 校验当前结果区，并在受理事务里为控制台运行分配目标。
type RunTargets interface {
	// ValidateRunRoot 检查选择的结果区当前可用，正式受理时仍需持锁复核。
	ValidateRunRoot(context.Context, string) error
	// AllocateRunTarget 在受理事务中为控制台运行分配独立结果目录，不写云端对象。
	AllocateRunTarget(context.Context, string, string) (dataset.TargetPin, error)
}

// WorkspaceResolver 重新确认原操作人仍为共享工作台启用成员。
type WorkspaceResolver interface {
	// ResolveWorkspace 用运行记录中的原操作人和范围重新解析身份，拒绝已停用成员。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// TokenResolver 重新确认客户 Key 启用且未过期，不需要原始秘密。
type TokenResolver interface {
	// ResolveToken 按运行记录的令牌标识重新验证客户授权，拒绝失效令牌，不读取明文。
	ResolveToken(context.Context, string, string) (auth.Identity, error)
}

// Input 携带解析后的数据集及目标标识；结果区仅供控制台工作流使用。
type Input struct {
	WorkflowVersion    int            `json:"workflow_version,omitempty"`
	DatasetID          string         `json:"dataset_id"`
	TargetDatasetID    string         `json:"target_dataset_id"`
	Parameters         map[string]any `json:"parameters,omitempty"`
	ConfirmExternal    bool           `json:"confirm_external"`
	ResultConnectionID string         `json:"-"`
}

// Selection 标识本次调用的固定入口和路径资源。
type Selection struct {
	Kind    string
	ID      string
	Version string
}

// Prepared 携带回执事务之外准备好的快照和完整执行计划。
type Prepared struct {
	run                entity.ExecutionRun
	steps              []entity.ExecutionStep
	snapshot           dataset.Snapshot
	resultConnectionID string
}

// View 仅返回安全状态和数据集引用，不能泄漏内部配置、位置或租约。
type View struct {
	ID              string                    `json:"run_id"`
	WorkflowVersion *int                      `json:"workflow_version,omitempty"`
	OperatorID      string                    `json:"operator_id,omitempty"`
	OperatorVersion string                    `json:"operator_version,omitempty"`
	Status          string                    `json:"status"`
	SnapshotID      string                    `json:"snapshot_id"`
	Steps           []StepView                `json:"steps"`
	Output          *dataset.DatasetReference `json:"output,omitempty"`
	Events          []TestEvent               `json:"events,omitempty"`
	Failure         *domain.Error             `json:"error,omitempty"`
}

// StepView 展示节点状态和本次调用的安全排查编号。
type StepView struct {
	NodeID    string `json:"node_id"`
	Status    string `json:"status"`
	RequestID string `json:"request_id"`
}

// Service 装配运行服务，构造时不启动后台循环或访问外部存储。
type Service struct {
	repository Repository
	workflows  Workflows
	directory  Directory
	data       Data
	targets    RunTargets
	workspace  WorkspaceResolver
	tokens     TokenResolver
}

// NewService 注入节点计划、数据、授权和调用能力，并固定本进程可用的算子实现。
func NewService(repository Repository, workflows Workflows, directory Directory, data Data, targets RunTargets, workspace WorkspaceResolver, tokens TokenResolver) *Service {
	return &Service{
		repository: repository,
		workflows:  workflows,
		directory:  directory,
		data:       data,
		targets:    targets,
		workspace:  workspace,
		tokens:     tokens,
	}
}
