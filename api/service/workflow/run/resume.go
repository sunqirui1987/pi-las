// 本文件只为已确认失败的原运行恢复已完成步骤，不重派未知提交。
package run

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
)

// resume 仅复制本人同版本全流程的成功输出。未知派发或仍在执行的任务不可重新提交。
func (s *Service) resume(ctx context.Context, next Prepared) error {
	scope := next.scope
	scope.ID = next.request.ResumeID
	prior, steps, err := s.repo.Get(ctx, scope)
	if err != nil {
		return err
	}
	invalid := domain.Problem("CONFLICT", "resume_run_id", "仅可继续相同输入、版本和依赖的已确认失败运行")
	sameInput := prior.Revision == next.request.Revision && prior.InputID == next.request.DatasetID
	fullRun := prior.Mode == graph.ModeAll && next.request.Mode == graph.ModeAll
	recoverable := prior.Status == runFailed && prior.Code != "MODEL_RESULT_UNKNOWN"
	if !sameInput || !fullRun || !recoverable || len(steps) != len(next.steps) {
		return invalid
	}
	inputs, err := s.repo.Inputs(ctx, scope, []string{prior.ID})
	if err != nil {
		return err
	}
	if !maps.Equal(inputs[prior.ID], next.request.Inputs) {
		return invalid
	}
	var plan operatortask.WorkflowSnapshot
	if err := json.Unmarshal(prior.Snapshot, &plan); err != nil {
		return err
	}
	// 与存储相同的 JSON 投影剔除不可持久化的内部对象引用。
	encoded, err := json.Marshal(operatortask.WorkflowSnapshot{
		ResultSnapshot: next.snapshot,
		Parents:        next.parents,
		Actions:        next.actions,
		Calls:          next.calls,
	})
	if err != nil {
		return err
	}
	var current operatortask.WorkflowSnapshot
	if err := json.Unmarshal(encoded, &current); err != nil {
		return err
	}
	sameDependencies := reflect.DeepEqual(plan.Parents, current.Parents) && maps.Equal(plan.Actions, current.Actions)
	samePlan := reflect.DeepEqual(plan.ResultSnapshot, current.ResultSnapshot) && reflect.DeepEqual(plan.Calls, current.Calls)
	if !sameDependencies || !samePlan {
		return invalid
	}
	for i, old := range steps {
		step := &next.steps[i]
		sameNode := old.RecipeID == step.RecipeID && old.RecipeVersion == step.RecipeVersion && old.NodeID == step.NodeID
		sameStep := old.Position == step.Position && old.OperatorID == step.OperatorID && old.Episode == step.Episode
		sameBinding := old.InputSource == step.InputSource && old.InputField == step.InputField && old.InputText == step.InputText
		sameOutput := old.OutputField == step.OutputField && old.Execution == step.Execution
		if old.Status == runRunning || old.Code == "MODEL_RESULT_UNKNOWN" || !sameNode || !sameStep || !sameBinding || !sameOutput {
			return invalid
		}
		if old.Status == runCompleted {
			step.Status = runCompleted
			step.OutputText = old.OutputText
			step.ArtifactID = old.ArtifactID
			continue
		}
		if old.TaskID != nil {
			// 子任务成功先于标注写入。恢复只读取原回执，投影失败绝不转换为一次新提交。
			output, err := s.nodes.RecoverStep(ctx, old, steps, plan)
			if err != nil {
				return err
			}
			if output != nil {
				step.Status = runCompleted
				step.OutputText = *output
			}
		}
	}
	return nil
}
