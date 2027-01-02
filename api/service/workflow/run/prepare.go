// 本文件按画布修订和实际分支固定各来源的录制，预检和受理共用。
package run

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// Request 使用最后保存的工作流修订和本次执行范围内的各个已登记数据集。
type Request struct {
	// Partition 仅由后台分区检查点提供，控制台请求不能指定内部绑定。
	Partition    *dataset.DirectoryBinding `json:"-"`
	Basis        string                    `json:"basis,omitempty"`
	Parallelism  int                       `json:"parallelism,omitempty"`
	ResumeID     string                    `json:"resume_run_id,omitempty"`
	Mode         string                    `json:"mode,omitempty"`
	TargetNodeID string                    `json:"target_node_id,omitempty"`
	Revision     int                       `json:"revision"`
	Inputs       map[string]string         `json:"inputs,omitempty"`
	DatasetID    string                    `json:"dataset_id"`
}

// Prepared 传递已固定的录制清单与有界步骤，只由服务端生成。
type Prepared struct {
	counts   map[string]int
	parents  map[string][]string
	actions  map[int64]string
	basis    string
	payload  []byte
	plan     operatortask.WorkflowSnapshot
	calls    map[int]operatortask.EpisodeCall
	scope    Scope
	request  Request
	snapshot dataset.WorkflowInput
	steps    []entity.WorkflowRunStep
}

// Prepare 在事务外读取输入录制并校验定义修订与预算。
func (s *Service) Prepare(ctx context.Context, id string, input Request) (Prepared, error) {
	scope, err := scopeForRun(ctx, id, "")
	if err != nil {
		return Prepared{}, err
	}
	if input.Parallelism < 0 || input.Parallelism > 4 || len(input.ResumeID) > 128 {
		return Prepared{}, domain.Problem("INVALID_INPUT", "parallelism", "并发条数应为 1 至 4")
	}
	if input.Revision <= 0 {
		return Prepared{}, domain.Problem("INVALID_INPUT", "revision", "请先保存工作流")
	}
	if len(input.DatasetID) > 128 {
		return Prepared{}, domain.Problem("INVALID_INPUT", "dataset_id", "请选择输入数据集")
	}
	definition, err := s.flows.Get(ctx, id)
	if err != nil {
		return Prepared{}, err
	}
	if definition.Revision != input.Revision {
		return Prepared{}, workflow.RevisionConflict()
	}
	if input.Mode == "" {
		input.Mode = graph.ModeAll
	}
	if err := s.repo.CheckActive(ctx, scope); err != nil {
		return Prepared{}, err
	}
	plan, err := graph.Compile(ctx, definition.Graph, s.nodes, input.Mode, input.TargetNodeID)
	if err != nil {
		return Prepared{}, err
	}
	data, err := s.resolveData(ctx, plan, input)
	if err != nil {
		return Prepared{}, err
	}
	compiled, err := s.compileSteps(ctx, scope.Workspace, plan.Work, data, input.Mode)
	if err != nil {
		return Prepared{}, err
	}
	// 全量运行在任何模型外发前固定发布根，恢复时也须与原计划一致。
	if input.Mode == graph.ModeAll {
		data.Output.ResultRoot, err = s.datasets.ResultTarget(ctx)
		if err != nil {
			return Prepared{}, err
		}
	}
	prepared := Prepared{
		counts:   data.Counts,
		parents:  data.Parents,
		actions:  data.Actions,
		calls:    compiled.Calls,
		scope:    scope,
		request:  input,
		snapshot: data.Output,
		steps:    compiled.Steps,
	}
	if input.Mode == graph.ModeNode {
		if err := s.pinDependencies(ctx, prepared); err != nil {
			return Prepared{}, err
		}
	}
	if input.ResumeID != "" {
		if err := s.resume(ctx, prepared); err != nil {
			return Prepared{}, err
		}
	}
	if err := prepared.freeze(); err != nil {
		return Prepared{}, err
	}
	return prepared, nil
}

// resolveData 只接受执行范围内的输入映射，所有登记均按当前成员身份重新读取。
func (s *Service) resolveData(ctx context.Context, plan *graph.Plan, input Request) (graph.Data, error) {
	ids := map[string]string{}
	for _, node := range plan.Inputs {
		id := input.Inputs[node]
		if node == graph.InputNode {
			id = input.DatasetID
		}
		if id == "" || len(id) > 128 {
			problem := domain.Problem("INVALID_GRAPH", "dataset_id", "请选择输入数据集")
			problem.NodeID = node
			return graph.Data{}, problem
		}
		ids[node] = id
	}
	for node := range input.Inputs {
		if node == graph.InputNode || ids[node] == "" {
			return graph.Data{}, domain.Problem("INVALID_INPUT", "inputs", "运行范围外的输入不可提交")
		}
	}
	if input.DatasetID != "" && ids[graph.InputNode] == "" {
		return graph.Data{}, domain.Problem("INVALID_INPUT", "dataset_id", "当前分支不使用主输入")
	}
	inputs := make(map[string]dataset.ResultSnapshot, len(ids))
	for _, node := range plan.Inputs {
		snapshot, err := s.datasets.CaptureWorkflowInput(ctx, ids[node], input.Partition)
		if err != nil {
			var problem *domain.Error
			if errors.As(err, &problem) && (problem.Code == "INVALID_INPUT" && problem.Field == "format" || problem.Code == "INVALID_SAMPLE") {
				issue := domain.Problem("INVALID_GRAPH", "format", problem.Message)
				issue.NodeID = node
				return graph.Data{}, errors.Join(issue, err)
			}
			return graph.Data{}, err
		}
		inputs[node] = snapshot
	}
	return plan.Resolve(ids, inputs)
}

const (
	maxRunSteps           = 4096
	maxEpisodeAnnotations = 64
)

// compileSteps 保留每条 Episode 的执行顺序，只引用同一 Episode 的先前字段。
func (s *Service) compileSteps(
	ctx context.Context,
	workspace string,
	plan []worknode.Instance,
	data graph.Data,
	mode string,
) (*worknode.Plan, error) {
	count := 0
	annotations := map[int64]int{}
	for _, node := range plan {
		for _, sample := range data.Samples[node.ID] {
			count++
			annotations[sample.Episode.Index]++
		}
	}
	if count > maxRunSteps {
		return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "每次运行最多处理 4096 个算子步骤")
	}
	for _, sample := range data.Output.Samples {
		if err := sample.ValidateAnnotations(); err != nil {
			return nil, err
		}
		if mode == graph.ModeAll && len(sample.Annotations)+annotations[sample.Episode.Index] > maxEpisodeAnnotations {
			return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "每条 Episode 最多保留 64 条工作流标注")
		}
	}
	compiled := worknode.NewPlan(count)
	for _, node := range plan {
		if err := s.nodes.AppendNode(ctx, workspace, compiled, node, data.Samples[node.ID]); err != nil {
			var problem *domain.Error
			if !errors.As(err, &problem) {
				return nil, err
			}
			// 输入映射错误定位到画布，依赖故障保留原错误码和安全诊断。
			located := *problem
			if problem.Code == "INVALID_INPUT" {
				located.Code = "INVALID_GRAPH"
			}
			located.NodeID = node.ID
			return nil, errors.Join(&located, err)
		}
	}
	if err := compiled.SplitVideo(data.Output.Samples, maxRunSteps); err != nil {
		return nil, err
	}
	return compiled, nil
}
