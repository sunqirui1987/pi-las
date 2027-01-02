// 本文件按录制和分支调度，先收束在途任务再开始下一步。
package run

import (
	"context"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/workflow/artifact"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
)

// readyBatch 以节点和录制为调度单位。同一组的窗口和步骤顺序执行，所有分支共用并发预算。
func readyBatch(steps []entity.WorkflowRunStep, parents map[string][]string) ([]int, int, int) {
	// groupKey 防止不同录制或节点共用进度。
	type groupKey struct {
		node    string
		episode int64
	}
	unfinished := make(map[groupKey]bool)
	active := make(map[string]int)
	running := make([]int, 0, 4)
	var candidates []int
	pending, failed := -1, -1
	for i, step := range steps {
		if step.Status == runCompleted {
			continue
		}
		key := groupKey{step.NodeID, step.Episode}
		if unfinished[key] {
			continue
		}
		unfinished[key] = true
		switch step.Status {
		case runFailed:
			failed = i
		case runRunning:
			running = append(running, i)
			active[step.NodeID]++
		case runPending:
			candidates = append(candidates, i)
		}
	}
	for _, i := range candidates {
		step := steps[i]
		waiting := false
		for _, parent := range parents[step.NodeID] {
			if unfinished[groupKey{parent, step.Episode}] {
				waiting = true
				break
			}
		}
		if !waiting && (pending < 0 || active[step.NodeID] < active[steps[pending].NodeID]) {
			pending = i
		}
	}
	return running, pending, failed
}

// advanceBatch 先收束所有分支的在途回执，再决定能否领取新的就绪步骤。
func (s *Service) advanceBatch(
	ctx context.Context,
	row entity.WorkflowRun,
	steps []entity.WorkflowRunStep,
	plan operatortask.WorkflowSnapshot,
) error {
	running, pending, failed := readyBatch(steps, plan.Parents)
	// 先读取在途回执。前一条可能已在两次领取之间失败，不能先补足并发再发现失败。
	for _, index := range running {
		step := steps[index]
		call := plan.Calls[step.Position]
		output, err := s.nodes.PollStep(ctx, step, steps, plan, call)
		if err != nil {
			return s.stopIfRejected(ctx, row, &step, err)
		}
		if output != nil {
			// 预览为附加产物。归档暂时失败时保留已成功的算子回执，首次查看可重试取片。
			if row.Mode == graph.ModeAll && output.DepthOutput != nil && step.TaskID != nil {
				archive, cancel := context.WithTimeout(ctx, 20*time.Second)
				_, err := s.datasets.ArchiveDepth(archive, plan.ResultRoot, dataset.DepthTask{ID: *step.TaskID, Output: output.DepthOutput})
				cancel()
				if err != nil {
					logging.FromContext(ctx).WarnContext(ctx, "workflow.depth_preview_unavailable", "node_id", step.NodeID, "episode", step.Episode)
				}
			}
			return s.completeStep(ctx, row, step, artifact.Group(steps, index), steps, plan.Calls, plan.WorkflowInput, output.Text)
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
