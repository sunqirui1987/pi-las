// 本文件受理、固定并投影数据集运行；外部存储校验不占用幂等事务。
package execution

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// Authorize 确认本入口与认证方式匹配；Key 不获得额外的控制台动作。
func Authorize(ctx context.Context, kind string) (auth.Identity, error) {
	identity, ok := auth.FromContext(ctx)
	if !ok {
		return auth.Identity{}, domain.Problem("UNAUTHENTICATED", "", "请提供有效的访问凭证")
	}
	if identity.ProjectID != domain.WorkspaceID || identity.Subject == "" {
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "运行仅支持共享工作台")
	}
	if kind == TestKind {
		return operator.PlatformIdentity(ctx)
	}
	if identity.Kind == auth.ProjectToken {
		return authz.Require(ctx, authz.ExecuteClient)
	}
	if identity.Kind == auth.ConsoleSession && kind == WorkflowKind {
		return authz.Require(ctx, authz.RunWorkflow)
	}
	return auth.Identity{}, domain.Problem("FORBIDDEN", "", "当前身份不能使用该运行入口")
}

// Prepare 核对版本和目标并冻结完整输入；重复请求命中回执时不调用本方法。
func (s *Service) Prepare(ctx context.Context, selection Selection, input Input) (Prepared, error) {
	identity, err := Authorize(ctx, selection.Kind)
	if err != nil {
		return Prepared{}, err
	}
	if err := validateInput(identity, selection, input); err != nil {
		return Prepared{}, err
	}
	ctx = readContext(ctx, identity)
	run := entity.ExecutionRun{
		Project: identity.ProjectID, ID: domain.ID("run_"), Status: Queued, Kind: selection.Kind,
		Source: string(identity.Kind), CreatedBy: identity.Subject, TargetID: input.TargetDatasetID, CreatedAt: time.Now().UTC(),
	}
	plan, err := s.plan(ctx, &run, selection, input.WorkflowVersion)
	if err != nil {
		return Prepared{}, err
	}
	if input.ResultConnectionID != "" {
		if err := s.targets.ValidateRunRoot(ctx, input.ResultConnectionID); err != nil {
			return Prepared{}, err
		}
	} else {
		target, err := s.data.Target(ctx, input.TargetDatasetID)
		if err != nil {
			return Prepared{}, err
		}
		run.Target, err = json.Marshal(target)
		if err != nil {
			return Prepared{}, err
		}
	}
	snapshot, err := s.data.Freeze(ctx, input.DatasetID)
	if err != nil {
		return Prepared{}, err
	}
	run.SnapshotID = snapshot.ID
	return Prepared{run: run, steps: plan, snapshot: snapshot, resultConnectionID: input.ResultConnectionID}, nil
}

// validateInput 要求运行目标和逐次外发确认；路径中的资源必须由服务端查找。
func validateInput(identity auth.Identity, selection Selection, input Input) error {
	if !validID(selection.ID) || !validID(input.DatasetID) {
		return domain.Problem("INVALID_INPUT", "dataset_id", "请选择有效的输入数据集")
	}
	consoleRun := identity.Kind == auth.ConsoleSession && selection.Kind == WorkflowKind
	if consoleRun {
		if !validID(input.ResultConnectionID) || len(input.ResultConnectionID) > 128 || input.TargetDatasetID != "" {
			return domain.Problem("INVALID_INPUT", "result_connection_id", "请选择可用的结果保存区")
		}
	} else if input.ResultConnectionID != "" || !validID(input.TargetDatasetID) ||
		input.DatasetID == input.TargetDatasetID || dataset.IsRunTargetID(input.TargetDatasetID) {
		return domain.Problem("INVALID_INPUT", "target_dataset_id", "请选择有效且不同的输入数据集和结果目标")
	}
	if !input.ConfirmExternal {
		return domain.Problem("INVALID_INPUT", "confirm_external", "请确认本次算子调用可发送处理所需的数据")
	}
	if selection.Kind == WorkflowKind {
		if input.WorkflowVersion < 1 {
			return domain.Problem("INVALID_INPUT", "workflow_version", "请选择已保存的工作流版本")
		}
	} else if !validID(selection.Version) || input.WorkflowVersion != 0 {
		return domain.Problem("INVALID_INPUT", "operator_version", "请选择有效的算子版本")
	}
	return nil
}

// validID 限制标识长度及字符；作用域仍由仓储查询强制校验。
func validID(id string) bool {
	return id != "" && len(id) <= 160 && strings.IndexFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.')
	}) == -1
}

// plan 保存精确服务配置，领取后不跟随算子目录或草稿的变化。
func (s *Service) plan(ctx context.Context, run *entity.ExecutionRun, selection Selection, number int) ([]entity.ExecutionStep, error) {
	nodes := []workflow.Node{{ID: "operator", OperatorID: selection.ID, Version: selection.Version}}
	if selection.Kind == WorkflowKind {
		ordered, err := s.workflows.ExecutionChain(ctx, selection.ID, number)
		if err != nil {
			return nil, err
		}
		if len(ordered) < 2 {
			return nil, domain.Problem("INVALID_GRAPH", "graph", "工作流缺少数据集算子")
		}
		run.WorkflowID = &selection.ID
		run.WorkflowVersion = &number
		nodes = ordered[1:]
	} else {
		run.OperatorID = selection.ID
		run.OperatorVersion = selection.Version
	}
	steps := make([]entity.ExecutionStep, 0, len(nodes))
	for position, node := range nodes {
		version, config, err := s.directory.Invocation(ctx, run.Project, node.OperatorID, node.Version)
		if err != nil {
			return nil, err
		}
		// 模型独立测试使用隔离的 Episode 证据入口，不能通过普通测试入口派发。
		if !version.HasDatasetPorts() || (selection.Kind == TestKind && config.Kind != operator.APIKind) {
			return nil, domain.Problem("INVALID_INPUT", "operator_id", "该版本不支持所选运行入口")
		}
		if selection.Kind != TestKind && version.Availability != "AVAILABLE" {
			return nil, domain.Problem("INVALID_INPUT", "operator_id", "该版本尚未开放正式运行")
		}
		if _, err := s.executor(config.Kind); err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(config)
		if err != nil {
			return nil, err
		}
		steps = append(steps, entity.ExecutionStep{
			Project: run.Project, RunID: run.ID, Position: position, NodeID: node.ID, OperatorID: node.OperatorID,
			Version: node.Version, Status: Queued, RequestID: domain.ID("out_"), Config: encoded,
		})
	}
	return steps, nil
}

// Enqueue 与幂等回执同事务提交，成功后才返回 202 的状态。
func (s *Service) Enqueue(ctx context.Context, prepared Prepared) (View, error) {
	if prepared.resultConnectionID != "" {
		target, err := s.targets.AllocateRunTarget(ctx, prepared.resultConnectionID, prepared.run.ID)
		if err != nil {
			return View{}, err
		}
		prepared.run.TargetID = target.DatasetID
		prepared.run.Target, err = json.Marshal(target)
		if err != nil {
			return View{}, err
		}
	}
	if err := s.data.SaveSnapshot(ctx, prepared.snapshot); err != nil {
		return View{}, err
	}
	if err := s.repository.Enqueue(ctx, prepared.run, prepared.steps); err != nil {
		return View{}, err
	}
	return view(prepared.run, prepared.steps)
}

// Get 按入口范围只读查询，轮询永远不会启动或重试任务。
func (s *Service) Get(ctx context.Context, selection Selection, runID string) (View, error) {
	identity, err := Authorize(ctx, selection.Kind)
	if err != nil {
		return View{}, err
	}
	run, steps, err := s.repository.Get(ctx, identity, selection, runID)
	if err != nil {
		return View{}, err
	}
	return view(run, steps)
}

// History 只列出同一共享工作流的控制台运行摘要。
func (s *Service) History(ctx context.Context, workflowID string) ([]View, error) {
	identity, err := Authorize(ctx, WorkflowKind)
	if err != nil {
		return nil, err
	}
	runs, err := s.repository.History(ctx, identity.ProjectID, workflowID)
	if err != nil {
		return nil, err
	}
	items := make([]View, 0, len(runs))
	for _, run := range runs {
		item, err := view(run, nil)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// view 只解码已定义的安全投影，内部执行参数不进入响应。
func view(run entity.ExecutionRun, steps []entity.ExecutionStep) (View, error) {
	result := View{
		ID: run.ID, WorkflowVersion: run.WorkflowVersion, OperatorID: run.OperatorID, OperatorVersion: run.OperatorVersion,
		Status: run.Status, SnapshotID: run.SnapshotID, Steps: make([]StepView, 0, len(steps)),
	}
	for _, step := range steps {
		result.Steps = append(result.Steps, StepView{NodeID: step.NodeID, Status: step.Status, RequestID: step.RequestID})
	}
	if len(run.Output) > 0 {
		if err := json.Unmarshal(run.Output, &result.Output); err != nil {
			return View{}, err
		}
	}
	if len(run.Failure) > 0 {
		if err := json.Unmarshal(run.Failure, &result.Failure); err != nil {
			return View{}, err
		}
	}
	return result, nil
}

// readContext 只为已授权执行补充内部依赖的读取，保留客户类型用于存储授权。
func readContext(ctx context.Context, identity auth.Identity) context.Context {
	if identity.Kind == auth.ProjectToken {
		identity.Actions = []string{authz.ExecuteClient, authz.ReadWorkflow, authz.ReadDataset}
	}
	return auth.WithIdentity(ctx, identity)
}
