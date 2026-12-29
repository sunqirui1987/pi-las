// 本文件提交缓存命中引用与局部运行终态，保持同一租约恢复边界。
package workflow

import (
	"context"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// pinnedSteps 返回局部执行计划中由既有产物满足的上游步骤。
func pinnedSteps(steps []entity.WorkflowRunStep, target string) []entity.WorkflowRunStep {
	for index, step := range steps {
		if step.NodeID == target {
			return steps[:index]
		}
	}
	return nil
}

// reuseArtifact 复核当前录制和算子资格，在持租约事务内固定产物引用。
func (s *RunService) reuseArtifact(ctx context.Context, row entity.WorkflowRun, snapshot dataset.ResultSnapshot, group []entity.WorkflowRunStep, result *entity.WorkflowNodeResult) error {
	first := group[0]
	if err := s.datasets.VerifyWorkflowInput(ctx, row.InputID, snapshot); err != nil {
		return s.stopIfRejected(ctx, row, &first, err)
	}
	err := s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
		if err := s.datasets.CheckWorkflowBinding(tx, row.InputID, snapshot); err != nil {
			return err
		}
		if err := s.checkReuseQualification(tx, row, group); err != nil {
			return err
		}
		for _, step := range group {
			step.ArtifactID = &result.ID
			step.Status = runCompleted
			if err := s.repo.UpdateStep(tx, step, runPending); err != nil {
				return err
			}
		}
		current.NextAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		return s.stopIfRejected(ctx, row, &first, err)
	}
	logging.FromContext(ctx).InfoContext(ctx, "workflow.node_reused", "node_id", first.NodeID, "episode", first.Episode, "source_run_id", result.RunID)
	return nil
}

// checkReuseQualification 禁止用旧产物绕开当前运行身份、资格和执行修订。
func (s *RunService) checkReuseQualification(ctx context.Context, row entity.WorkflowRun, steps []entity.WorkflowRunStep) error {
	if _, err := s.accounts.ResolveWorkspace(ctx, row.Subject, row.WorkspaceID); err != nil {
		return err
	}
	checked := make(map[string]bool)
	for _, step := range steps {
		if step.Execution == "" || step.Execution != worknode.ExecutionRevision(step.OperatorID) {
			return domain.Problem("CONFLICT", "", "算子执行修订已变化，请重新运行")
		}
		if checked[step.OperatorID] {
			continue
		}
		available, err := s.tasks.Available(ctx, row.WorkspaceID, step.OperatorID)
		if err != nil {
			return err
		}
		if !available {
			return domain.Problem("NO_ALLOWED_ROUTE", "", "算子当前没有运行资格")
		}
		checked[step.OperatorID] = true
	}
	return nil
}

// finishLocal 保存用户私有回执；局部运行不登记共享数据集。
func (s *RunService) finishLocal(ctx context.Context, row entity.WorkflowRun, steps []entity.WorkflowRunStep, snapshot dataset.ResultSnapshot) error {
	if err := s.datasets.VerifyWorkflowInput(ctx, row.InputID, snapshot); err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	err := s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
		if _, err := s.accounts.ResolveWorkspace(tx, row.Subject, row.WorkspaceID); err != nil {
			return err
		}
		if err := s.datasets.CheckWorkflowBinding(tx, row.InputID, snapshot); err != nil {
			return err
		}
		now := time.Now().UTC()
		current.EndedAt = &now
		current.Status = runCompleted
		return nil
	})
	if err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	logCompleted(ctx, steps, "")
	return nil
}

// logCompleted 只记录已提交终态的范围和逐 Episode 数量。
func logCompleted(ctx context.Context, steps []entity.WorkflowRunStep, resultID string) {
	calculated, reused := 0, 0
	for i := 0; i < len(steps); {
		group := nodeGroup(steps, i)
		if group[0].TaskID == nil {
			reused++
		} else {
			calculated++
		}
		i += len(group)
	}
	logging.FromContext(ctx).InfoContext(ctx, "workflow.completed",
		"calculated_episodes", calculated, "reused_episodes", reused, "result_dataset_id", resultID)
}
