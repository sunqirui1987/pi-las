// Package run 受理工作流并在队列租约内推进原运行，不直接执行算子。
package run

import (
	"context"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

const (
	runPending   = "PENDING"
	runRunning   = "RUNNING"
	runCompleted = "COMPLETED"
	runFailed    = "FAILED"
	runLifetime  = 24 * time.Hour
)

// Scope 将运行查询限制到工作台、流程和原发起者。
type Scope struct {
	Workspace string
	Workflow  string
	Subject   string
	ID        string
}

// Repository 管理编排事务和已提交的检查点。
type Repository interface {
	// Create 在受理事务内按定义修订固定快照，并提交运行及步骤。
	Create(ctx context.Context, row *entity.WorkflowRun, revision int, steps []entity.WorkflowRunStep, inputs map[string]string) error
	// Inputs 仅批量公开当前发起人所选运行的额外数据集编号。
	Inputs(context.Context, Scope, []string) (map[string]map[string]string, error)
	// List 按发起人范围列出最近运行。
	List(context.Context, Scope) ([]entity.WorkflowRun, error)
	// CheckActive 返回当前发起人已有的未结束运行。
	CheckActive(context.Context, Scope) error
	// Progress 仅查询结算状态及结果存在性，不加载运行快照或步骤。
	Progress(context.Context, Scope) (entity.WorkflowRun, error)
	// Get 在一致快照内读取指定运行及步骤。
	Get(context.Context, Scope) (entity.WorkflowRun, []entity.WorkflowRunStep, error)
	// FindArtifact 查询同一发起人最近一次匹配的实际产物。
	FindArtifact(context.Context, CacheKey) (*entity.WorkflowNodeResult, error)
	// SaveArtifact 在持租约事务内写入完整节点产物。
	SaveArtifact(context.Context, entity.WorkflowNodeResult) error
	// Work 读取后台当前运行的已持久化步骤。
	Work(context.Context, entity.WorkflowRun) ([]entity.WorkflowRunStep, error)
	// Advance 持有效租约推进，并与内部任务、结果登记共享原子事务。
	Advance(context.Context, entity.WorkflowRun, func(context.Context, *entity.WorkflowRun) error) error
	// UpdateStep 在 Advance 事务内保存单步检查点。
	UpdateStep(context.Context, entity.WorkflowRunStep, string) error
}

// Accounts 用原发起人身份复核工作台权限。
type Accounts interface {
	// ResolveWorkspace 返回当前可用的账号身份。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// Service 调度工作节点并持久化检查点，不直接执行算子。
type Service struct {
	flows    *workflow.Service
	datasets *dataset.DatasetService
	accounts Accounts
	repo     Repository
	nodes    *worknode.Service
}

// NewService 注入编排依赖，不启动后台循环。
func NewService(
	flows *workflow.Service,
	datasets *dataset.DatasetService,
	accounts Accounts,
	repo Repository,
	nodes *worknode.Service,
) *Service {
	return &Service{
		flows:    flows,
		datasets: datasets,
		accounts: accounts,
		repo:     repo,
		nodes:    nodes,
	}
}

// scopeForRun 只接受共享控制台身份，不使用工作流创建人代理。
func scopeForRun(ctx context.Context, workflow, id string) (Scope, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Scope{}, err
	}
	return Scope{
		Workspace: actor.WorkspaceID,
		Workflow:  workflow,
		Subject:   actor.Subject,
		ID:        id,
	}, nil
}
