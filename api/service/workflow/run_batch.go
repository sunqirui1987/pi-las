// 本文件选择同一租约内可推进的 Episode，并校验人工续跑的检查点。
package workflow

import (
	"context"
	"encoding/json"
	"reflect"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// resume 仅复制本人同版本全流程的成功输出。未知派发或仍在执行的任务不可重新提交。
func (s *RunService) resume(ctx context.Context, next PreparedRun) error {
	scope := next.scope
	scope.ID = next.request.ResumeID
	prior, steps, err := s.repo.Get(ctx, scope)
	if err != nil {
		return err
	}
	invalid := domain.Problem("CONFLICT", "resume_run_id", "仅可继续相同输入、版本和依赖的已确认失败运行")
	sameInput := prior.Revision == next.request.Revision && prior.InputID == next.request.DatasetID
	fullRun := prior.Mode == ModeAll && next.request.Mode == ModeAll
	recoverable := prior.Status == runFailed && prior.Code != "MODEL_RESULT_UNKNOWN"
	if !sameInput || !fullRun || !recoverable || len(steps) != len(next.steps) {
		return invalid
	}
	var plan operatortask.WorkflowSnapshot
	if err := json.Unmarshal(prior.Snapshot, &plan); err != nil {
		return err
	}
	// 与存储相同的 JSON 投影剔除不可持久化的内部对象引用。
	encoded, err := json.Marshal(operatortask.WorkflowSnapshot{
		ResultSnapshot: next.snapshot,
		Calls:          next.calls,
	})
	if err != nil {
		return err
	}
	var current operatortask.WorkflowSnapshot
	if err := json.Unmarshal(encoded, &current); err != nil {
		return err
	}
	if !reflect.DeepEqual(plan.ResultSnapshot, current.ResultSnapshot) || !reflect.DeepEqual(plan.Calls, current.Calls) {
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

// advanceBatch 只在一个画布节点内并发，不跨越同条未完成的步骤。每次持租只提交一个状态变化。
func (s *RunService) advanceBatch(ctx context.Context, row entity.WorkflowRun, steps []entity.WorkflowRunStep, plan operatortask.WorkflowSnapshot, start int) error {
	running := make([]int, 0, 4)
	pending, failed := -1, -1
	var episode int64 = -1
	for i := start; i < len(steps) && steps[i].NodeID == steps[start].NodeID; i++ {
		step := steps[i]
		if step.Status == runCompleted || step.Episode == episode {
			continue
		}
		episode = step.Episode
		switch step.Status {
		case runFailed:
			failed = i
		case runRunning:
			running = append(running, i)
		case runPending:
			if pending < 0 {
				pending = i
			}
		}
	}
	// 先读取在途回执。前一条可能已在两次领取之间失败，不能先补足并发再发现失败。
	for _, index := range running {
		step := steps[index]
		call := plan.Calls[step.Position]
		output, err := s.nodes.PollStep(ctx, step, steps, plan, call)
		if err != nil {
			return s.stopIfRejected(ctx, row, &step, err)
		}
		if output != nil {
			return s.completeStep(ctx, row, step, nodeGroup(steps, index), steps, plan.Calls, plan.ResultSnapshot, *output)
		}
	}
	if failed < 0 && pending >= 0 && len(running) < max(1, plan.Parallelism) {
		return s.advanceStep(ctx, row, pending, steps, plan)
	}
	if len(running) > 0 {
		return s.repo.Advance(ctx, row, func(_ context.Context, current *entity.WorkflowRun) error {
			current.NextAt = time.Now().UTC().Add(tickDelay)
			return nil
		})
	}
	if failed >= 0 {
		return s.fail(ctx, row, nil, domain.Problem(steps[failed].Code, "", "工作流步骤失败"))
	}
	return domain.Problem("WORKFLOW_FAILED", "", "运行状态无效")
}
