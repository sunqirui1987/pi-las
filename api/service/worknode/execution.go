// 本文件在工作节点内提交单条算子任务并整理回执，租约和运行事务由工作流持有。
package worknode

import (
	"context"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

const (
	stepPending   = "PENDING"
	stepRunning   = "RUNNING"
	stepCompleted = "COMPLETED"
)

// SubmitStep 在父运行事务中绑定当前 Episode 的实际输入，不允许跨条或读取未提交值。
func (s *Service) SubmitStep(ctx context.Context, step entity.WorkflowRunStep, steps []entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall, requestID string) (string, error) {
	call := calls[step.Position]
	template, ok := s.contracts[step.OperatorID].Template(call.Template)
	if !ok {
		return "", domain.Problem("INVALID_INPUT", "template", "工作节点模板已失效")
	}
	payload, err := assemble(template, call, step, steps, calls)
	if err != nil {
		return "", err
	}
	task, err := s.tasks.SubmitWorkflow(ctx, operatortask.TaskSubmit{
		TaskRef: operatortask.TaskRef{OperatorID: step.OperatorID},
		Data:    payload,
		Episode: &call,
	}, requestID)
	if err != nil {
		return "", err
	}
	return task.Metadata.ID, nil
}

// PollStep 只查询原子任务。nil 表示继续等待，空文本仍然是完整结果。
func (s *Service) PollStep(ctx context.Context, step entity.WorkflowRunStep, steps []entity.WorkflowRunStep, snapshot operatortask.WorkflowSnapshot, call operatortask.EpisodeCall) (*string, error) {
	task, err := s.tasks.PollWorkflow(ctx, operatortask.TaskPoll{
		TaskRef: operatortask.TaskRef{OperatorID: step.OperatorID},
		ID:      *step.TaskID,
	})
	if err != nil {
		return nil, err
	}
	switch task.Metadata.Status {
	case stepPending, stepRunning:
		return nil, nil
	case stepCompleted:
		return s.projectStep(step, steps, snapshot, call, task.Data)
	default:
		return nil, domain.Problem(task.Metadata.Code, "", task.Metadata.Message)
	}
}

// ApplyResult 在发布副本中追加命名输出，只有声明动作分段的步骤才更新动作轨道。
func ApplyResult(sample *dataset.PreviewSample, step entity.WorkflowRunStep, call operatortask.EpisodeCall) error {
	if call.Mapping.ActionSegments {
		if err := sample.ApplyActionSummary(step.OutputText); err != nil {
			return err
		}
	}
	sample.Annotations = append(sample.Annotations, dataset.Annotation{
		ID:         step.RunID + "/" + step.NodeID + "/" + step.OutputField,
		Node:       step.NodeName,
		Field:      step.OutputField,
		Kind:       call.Mapping.WindowKind,
		ValueType:  call.Output.Type,
		Semantic:   call.Output.Semantic,
		OperatorID: step.OperatorID,
		Text:       step.OutputText,
	})
	encoded, err := json.Marshal(sample.Annotations)
	if err != nil {
		return err
	}
	if len(sample.Annotations) > 64 || len(encoded) > 8<<20 {
		return domain.Problem("DATASET_LIMIT", "annotations", "标注数量或编码体积超出导出上限")
	}
	return nil
}

// CheckDependencies 拒绝更换连接或策略后继续执行和发布，按算子复用本次检查。
func (s *Service) CheckDependencies(ctx context.Context, workspace string, plan operatortask.WorkflowSnapshot) error {
	// dependency 固定同次检查读取的声明和连接修订。
	type dependency struct {
		definition operator.TaskDefinition
		revision   string
	}
	checked := make(map[string]dependency)
	for _, call := range plan.Calls {
		current, found := checked[call.Operator]
		if !found {
			entry, state, err := s.tasks.WorkflowOperator(ctx, workspace, call.Operator)
			if err != nil {
				return err
			}
			current = dependency{definition: entry.Definition, revision: state.Revision}
			checked[call.Operator] = current
		}
		if !call.Matches(current.definition, current.revision) {
			return domain.Problem("CONFLICT", "operator_id", "算子声明或依赖已变化，请重新发起运行")
		}
	}
	return nil
}

// CheckReuse 仅允许已登记、可复用且执行修订一致的步骤命中缓存。
func (s *Service) CheckReuse(ctx context.Context, workspace string, steps []entity.WorkflowRunStep) error {
	revisions := make(map[string]string)
	for _, step := range steps {
		revision, found := revisions[step.OperatorID]
		if !found {
			entry, _, err := s.tasks.WorkflowOperator(ctx, workspace, step.OperatorID)
			if err != nil {
				return err
			}
			revision = ExecutionRevision(entry.Definition)
			revisions[step.OperatorID] = revision
		}
		if revision == "" || step.Execution != revision {
			return domain.Problem("CONFLICT", "", "算子执行修订已变化，请重新运行")
		}
	}
	return nil
}

// RecoverStep 仅对本人原运行的已确认失败允许再次执行，已成功的子任务只重做本地投影。
func (s *Service) RecoverStep(ctx context.Context, step entity.WorkflowRunStep, steps []entity.WorkflowRunStep, snapshot operatortask.WorkflowSnapshot) (*string, error) {
	task, err := s.tasks.PollWorkflow(ctx, operatortask.TaskPoll{
		TaskRef: operatortask.TaskRef{OperatorID: step.OperatorID},
		ID:      *step.TaskID,
	})
	if err != nil {
		return nil, err
	}
	if task.Metadata.Status == stepCompleted {
		value, err := s.projectStep(step, steps, snapshot, snapshot.Calls[step.Position], task.Data)
		if err != nil {
			return nil, domain.Problem("CONFLICT", "resume_run_id", "算子已成功，原结果不符合标注契约，禁止重新派发")
		}
		return value, nil
	}
	if task.Metadata.Status != "FAILED" || task.Metadata.Code == "MODEL_RESULT_UNKNOWN" || task.Metadata.Code == "OPERATOR_OUTPUT_INVALID" {
		return nil, domain.Problem("CONFLICT", "resume_run_id", "原任务未收束或结果不可重试")
	}
	return nil, nil
}

// projectStep 从成功回执转换标注，失败保留原任务号供定位。
func (s *Service) projectStep(step entity.WorkflowRunStep, steps []entity.WorkflowRunStep, snapshot operatortask.WorkflowSnapshot, call operatortask.EpisodeCall, data []byte) (*string, error) {
	template, ok := s.contracts[step.OperatorID].Template(call.Template)
	if !ok {
		return nil, domain.Problem("CONFLICT", "template", "任务模板已变化")
	}
	output, err := projectOutput(template, call, data)
	if err != nil {
		return nil, domain.Problem("PROJECTION_INVALID", "output", "算子已完成，结果类型、时间或大小不符合标注限制")
	}
	if call.WindowEnd > 0 && !call.Partial {
		output, err = mergeWindows(steps, step, snapshot.Calls, output)
		if err != nil {
			return nil, domain.Problem("PROJECTION_INVALID", "output", "算子已完成，结果类型、时间或大小不符合标注限制")
		}
	}
	if !call.Mapping.ActionSegments {
		return &output, nil
	}
	// 先在副本上验证动作区间，下游只能看到能写回该条录制的值。
	for _, sample := range snapshot.Samples {
		if sample.Episode.Index == step.Episode {
			if err := sample.ApplyActionSummary(output); err != nil {
				return nil, domain.Problem("PROJECTION_INVALID", "output", "算子已完成，结果类型、时间或大小不符合标注限制")
			}
			return &output, nil
		}
	}
	return nil, domain.Problem("INPUT_REVISION_CHANGED", "episode", "找不到工作节点对应的 Episode")
}
