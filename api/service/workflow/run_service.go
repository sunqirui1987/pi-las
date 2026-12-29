// 本文件管理运行权限、输入预检与控制台状态视图。
package workflow

import (
	"context"
	"encoding/json"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

const (
	runPending   = "PENDING"
	runRunning   = "RUNNING"
	runCompleted = "COMPLETED"
	runFailed    = "FAILED"
	runLifetime  = 24 * time.Hour
	// ModeAll 计算完整链并发布共享结果。
	ModeAll = "all"
	// ModeNode 只重新计算选中节点。
	ModeNode = "node"
	// ModeThrough 复用或补算到选中的节点。
	ModeThrough = "through"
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
	// CheckActive 返回当前发起人已有的未结束运行。
	CheckActive(context.Context, RunScope) error
	// LatestRuns 按工作台和发起人读取每个可见流程的最近运行摘要。
	LatestRuns(ctx context.Context, workspace, subject string, workflows []string) (map[string]LatestRun, error)
	// Get 在一致快照内读取指定运行及步骤。
	Get(context.Context, RunScope) (entity.WorkflowRun, []entity.WorkflowRunStep, error)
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

// RunAccounts 用原发起人身份复核工作台权限。
type RunAccounts interface {
	// ResolveWorkspace 返回当前可用的账号身份。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// RunService 调度工作节点并持久化检查点，不直接执行算子。
type RunService struct {
	flows    *Service
	datasets *dataset.DatasetService
	accounts RunAccounts
	repo     RunRepository
	nodes    *worknode.Service
}

// NewRunService 注入编排依赖，不启动后台循环。
func NewRunService(flows *Service, datasets *dataset.DatasetService, accounts RunAccounts, repo RunRepository, nodes *worknode.Service) *RunService {
	return &RunService{flows: flows, datasets: datasets, accounts: accounts, repo: repo, nodes: nodes}
}

// RunRequest 使用最后保存的工作流修订和一个已登记数据集。
type RunRequest struct {
	Parallelism  int    `json:"parallelism,omitempty"`
	ResumeID     string `json:"resume_run_id,omitempty"`
	Mode         string `json:"mode,omitempty"`
	TargetNodeID string `json:"target_node_id,omitempty"`
	Revision     int    `json:"revision"`
	DatasetID    string `json:"dataset_id"`
}

// RunView 向原发起人公开状态及成功后的共享结果编号。
type RunView struct {
	Mode          string        `json:"mode"`
	TargetNodeID  string        `json:"target_node_id,omitempty"`
	Layout        *RunLayout    `json:"layout,omitempty"`
	ID            string        `json:"run_id"`
	Version       int           `json:"version"`
	Revision      int           `json:"revision"`
	InputID       string        `json:"input_dataset_id"`
	ResultID      string        `json:"result_dataset_id,omitempty"`
	ResultDeleted bool          `json:"result_dataset_deleted,omitempty"`
	Status        string        `json:"status"`
	Code          string        `json:"code,omitempty"`
	StartedAt     time.Time     `json:"started_at"`
	EndedAt       *time.Time    `json:"ended_at,omitempty"`
	Steps         []RunStepView `json:"steps,omitempty"`
}

// RunStepView 只公开已提交的适配结果和安全步骤状态。
type RunStepView struct {
	WindowStart float64      `json:"window_start,omitempty"`
	WindowEnd   float64      `json:"window_end,omitempty"`
	Partial     bool         `json:"partial,omitempty"`
	Output      *OutputValue `json:"output,omitempty"`
	Reused      bool         `json:"reused,omitempty"`
	Position    int          `json:"position"`
	Episode     int64        `json:"episode"`
	NodeID      string       `json:"node_id"`
	NodeName    string       `json:"node_name"`
	OperatorID  string       `json:"operator_id"`
	Status      string       `json:"status"`
	Code        string       `json:"code,omitempty"`
}

// PreparedRun 传递已固定的录制清单与有界步骤，只由服务端生成。
type PreparedRun struct {
	calls    map[int]operatortask.EpisodeCall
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
	if input.Parallelism < 0 || input.Parallelism > 4 || len(input.ResumeID) > 128 {
		return PreparedRun{}, domain.Problem("INVALID_INPUT", "parallelism", "并发条数应为 1 至 4")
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
	if input.Mode == "" {
		input.Mode = ModeAll
	}
	full := input.Mode == ModeAll && input.TargetNodeID == ""
	local := (input.Mode == ModeNode || input.Mode == ModeThrough) && nodeID.MatchString(input.TargetNodeID) && input.TargetNodeID != InputNode && input.TargetNodeID != OutputNode
	if !full && !local {
		return PreparedRun{}, domain.Problem("INVALID_INPUT", "mode", "请选择有效的运行范围和目标节点")
	}
	if err := s.repo.CheckActive(ctx, scope); err != nil {
		return PreparedRun{}, err
	}
	plan, err := s.flows.plan(ctx, definition.Graph, input)
	if err != nil {
		return PreparedRun{}, err
	}
	snapshot, err := s.datasets.CaptureWorkflowInput(ctx, input.DatasetID)
	if err != nil {
		return PreparedRun{}, err
	}
	compiled, err := s.compileSteps(ctx, scope.Workspace, plan, snapshot, input.Mode)
	if err != nil {
		return PreparedRun{}, err
	}
	prepared := PreparedRun{
		calls:    compiled.Calls,
		scope:    scope,
		request:  input,
		snapshot: snapshot,
		steps:    compiled.Steps,
	}
	if input.Mode == ModeNode {
		if err := s.pinDependencies(ctx, prepared); err != nil {
			return PreparedRun{}, err
		}
	}
	if input.ResumeID != "" {
		if err := s.resume(ctx, prepared); err != nil {
			return PreparedRun{}, err
		}
	}
	return prepared, nil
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
	plan := operatortask.WorkflowSnapshot{
		ResultSnapshot: input.snapshot,
		Calls:          input.calls,
		Parallelism:    max(1, input.request.Parallelism),
		ResumeID:       input.request.ResumeID,
	}
	if err := s.nodes.CheckDependencies(ctx, scope.Workspace, plan); err != nil {
		return RunView{}, err
	}
	payload, err := json.Marshal(plan)
	if err != nil {
		return RunView{}, err
	}
	if len(payload) > 32<<20 {
		return RunView{}, domain.Problem("DATASET_LIMIT", "dataset_id", "运行计划过大，请分批处理")
	}
	now := time.Now().UTC()
	row := entity.WorkflowRun{WorkspaceID: scope.Workspace, ID: domain.ID("run_"), WorkflowID: scope.Workflow,
		Subject: scope.Subject, InputID: input.request.DatasetID, Snapshot: payload, Revision: input.request.Revision,
		Mode: input.request.Mode, TargetNodeID: input.request.TargetNodeID,
		RequestID: requestID, Status: runPending, StartedAt: now, NextAt: now, DeadlineAt: now.Add(runLifetime)}
	if input.request.Mode == ModeNode {
		if err := s.checkReuseQualification(ctx, row, pinnedSteps(input.steps, row.TargetNodeID)); err != nil {
			return RunView{}, err
		}
	}
	for i := range input.steps {
		input.steps[i].WorkspaceID = scope.Workspace
		input.steps[i].RunID = row.ID
		if input.steps[i].ArtifactID != nil {
			input.steps[i].OutputText = ""
		}
	}
	if err := s.repo.Create(ctx, &row, input.request.Revision, input.steps); err != nil {
		return RunView{}, err
	}
	return runView(row, nil, nil), nil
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
		views = append(views, runView(row, nil, nil))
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
	var plan operatortask.WorkflowSnapshot
	if err := json.Unmarshal(row.Snapshot, &plan); err != nil {
		return RunView{}, err
	}
	view := runView(row, steps, plan.Calls)
	layout, err := s.runLayout(ctx, row, plan.ResultSnapshot)
	if err != nil {
		return RunView{}, err
	}
	view.Layout = &layout
	return view, nil
}

// scopeForRun 只接受共享控制台身份，不使用工作流创建人代理。
func scopeForRun(ctx context.Context, workflow, id string) (RunScope, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return RunScope{}, err
	}
	return RunScope{Workspace: actor.WorkspaceID, Workflow: workflow, Subject: actor.Subject, ID: id}, nil
}

// runView 从回执中排除原录制和内部任务正文。
func runView(row entity.WorkflowRun, steps []entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall) RunView {
	view := RunView{ID: row.ID, Version: row.ReleaseVersion, Revision: row.Revision, InputID: row.InputID, ResultID: row.ResultID, Mode: row.Mode, TargetNodeID: row.TargetNodeID,
		Status: row.Status, Code: row.Code, StartedAt: row.StartedAt, EndedAt: row.EndedAt}
	// 全部运行成功时原子发布结果；回执投影会省略已删除的共享结果编号。
	view.ResultDeleted = row.Mode == ModeAll && row.Status == runCompleted && row.ResultID == ""
	for _, step := range steps {
		item := RunStepView{Position: step.Position, Episode: step.Episode, NodeID: step.NodeID,
			NodeName: step.NodeName, OperatorID: step.OperatorID, Status: step.Status, Code: step.Code}
		call := calls[step.Position]
		item.WindowStart = call.WindowStart
		item.WindowEnd = call.WindowEnd
		item.Partial = call.Partial
		if step.Status == runCompleted {
			item.Output = &OutputValue{Field: step.OutputField, Type: worknode.TextType, Text: step.OutputText}
			item.Reused = step.TaskID == nil
		}
		view.Steps = append(view.Steps, item)
	}
	return view
}
