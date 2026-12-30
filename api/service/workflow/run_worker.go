// 本文件推进已受理流程，重启后继续从原算子任务检查点结算。
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

const (
	tickDelay       = 200 * time.Millisecond
	runWorkBudget   = 38 * time.Second
	runUpdateBudget = 5 * time.Second
)

// RunLease 覆盖单次编排预算及取消后的结算窗口。
const RunLease = 50 * time.Second

// RunClaimed 只推进已领取运行的一个检查点；等待子任务时归还执行名额。
func (s *RunService) RunClaimed(ctx context.Context, row *entity.WorkflowRun) {
	work, cancel := context.WithTimeout(ctx, runWorkBudget)
	defer cancel()
	logger := logging.FromContext(work).With("request_id", row.RequestID, "workspace_id", row.WorkspaceID,
		"run_id", row.ID, "workflow_id", row.WorkflowID, "workflow_version", row.ReleaseVersion,
		"mode", row.Mode, "target_node_id", row.TargetNodeID)
	work = logging.WithLogger(work, logger)
	// 例行领取可能只检查未完成的子任务，实际步骤变化和终态单独记录。
	logger.DebugContext(work, "workflow.claimed")
	steps, err := s.repo.Work(work, *row)
	if err == nil {
		err = s.advance(work, *row, steps)
	}
	if err != nil && ctx.Err() == nil {
		logger.LogAttrs(work, slog.LevelError, "workflow.advance_incomplete", logging.ErrorAttrs(err)...)
	}
}

// advance 根据检查点判定继续原任务、提交新的子任务或发布结果。
func (s *RunService) advance(ctx context.Context, row entity.WorkflowRun, steps []entity.WorkflowRunStep) error {
	if !time.Now().Before(row.DeadlineAt) {
		return s.fail(ctx, row, nil, domain.Problem("TIMEOUT", "", "工作流运行已到期"))
	}
	actor, err := s.accounts.ResolveWorkspace(ctx, row.Subject, row.WorkspaceID)
	if err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	ctx = auth.WithIdentity(ctx, actor)
	var plan operatortask.WorkflowSnapshot
	if err := json.Unmarshal(row.Snapshot, &plan); err != nil {
		return err
	}
	snapshot := plan.ResultSnapshot
	for index, step := range steps {
		if step.Status != runCompleted {
			return s.advanceBatch(ctx, row, steps, plan, index)
		}
	}
	if err := s.nodes.CheckDependencies(ctx, row.WorkspaceID, plan); err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	if row.Mode != ModeAll {
		return s.finishLocal(ctx, row, steps, snapshot)
	}
	return s.publish(ctx, row, steps, plan)
}

// advanceStep 只读取现有任务，或在同一事务登记任务与关联编号。
func (s *RunService) advanceStep(ctx context.Context, row entity.WorkflowRun, index int, steps []entity.WorkflowRunStep, plan operatortask.WorkflowSnapshot) error {
	snapshot := plan.ResultSnapshot
	step := steps[index]
	call := plan.Calls[step.Position]
	if call.Operator != step.OperatorID {
		return s.fail(ctx, row, &step, domain.Problem("FORBIDDEN", "", "运行缺少有效的算子映射"))
	}
	group := nodeGroup(steps, index)
	var dependencies []entity.WorkflowRunStep
	if row.Mode == ModeNode {
		dependencies = pinnedSteps(steps, row.TargetNodeID)
		if len(dependencies) > 0 && group[0].Position == step.Position {
			if err := s.datasets.VerifyWorkflowInput(ctx, row.InputID, snapshot); err != nil {
				return s.stopIfRejected(ctx, row, &step, err)
			}
		}
	}
	if group[0].Position == step.Position && row.Mode != ModeNode {
		scope := RunScope{Workspace: row.WorkspaceID, Workflow: row.WorkflowID, Subject: row.Subject}
		result, err := s.findArtifact(ctx, scope, row.InputID, snapshot, plan.Calls, group, steps)
		if err != nil {
			return err
		}
		if result != nil {
			return s.reuseArtifact(ctx, row, snapshot, group, result)
		}
	}
	err := s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
		if err := s.datasets.CheckWorkflowBinding(tx, row.InputID, snapshot); err != nil {
			return err
		}
		if len(dependencies) > 0 {
			if err := s.checkReuseQualification(tx, row, dependencies); err != nil {
				return err
			}
		}
		taskID, err := s.nodes.SubmitStep(tx, step, steps, plan.Calls, row.RequestID)
		if err != nil {
			return err
		}
		step.TaskID = &taskID
		step.Status = runRunning
		current.NextAt = time.Now().UTC()
		return s.repo.UpdateStep(tx, step, runPending)
	})
	if err != nil {
		step.Status = runPending
		step.TaskID = nil
		return s.stopIfRejected(ctx, row, &step, err)
	}
	logging.FromContext(ctx).InfoContext(ctx, "workflow.step_queued", "node_id", step.NodeID, "episode", step.Episode, "task_id", *step.TaskID)
	return nil
}

// completeStep 在租约内提交已确认的结果，只有完整的本地节点才生成缓存。
func (s *RunService) completeStep(ctx context.Context, row entity.WorkflowRun, step entity.WorkflowRunStep, group, steps []entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall, snapshot dataset.ResultSnapshot, output string) error {
	err := s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
		current.NextAt = time.Now().UTC()
		step.Status = runCompleted
		step.OutputText = output
		if group[len(group)-1].Position == step.Position && !slices.ContainsFunc(group, func(item entity.WorkflowRunStep) bool {
			return item.Execution == ""
		}) {
			result, err := newArtifact(row, snapshot, calls, group, steps, step)
			if err != nil {
				return err
			}
			if err := s.repo.SaveArtifact(tx, result); err != nil {
				return err
			}
			step.ArtifactID = &result.ID
		}
		return s.repo.UpdateStep(tx, step, runRunning)
	})
	if err == nil {
		logging.FromContext(ctx).InfoContext(ctx, "workflow.step_completed", "node_id", step.NodeID, "episode", step.Episode, "task_id", *step.TaskID)
	}
	return err
}

// publish 在事务外复核录制，成功后的登记与终态必须在同一事务提交。
func (s *RunService) publish(ctx context.Context, row entity.WorkflowRun, steps []entity.WorkflowRunStep, plan operatortask.WorkflowSnapshot) error {
	snapshot := plan.ResultSnapshot
	if err := s.datasets.VerifyWorkflowInput(ctx, row.InputID, snapshot); err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	release, err := s.flows.release(ctx, row.WorkspaceID, row.WorkflowID, row.ReleaseVersion)
	if err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	byEpisode := make(map[int64]int, len(snapshot.Samples))
	for index, sample := range snapshot.Samples {
		byEpisode[sample.Episode.Index] = index
	}
	for _, step := range steps {
		if plan.Calls[step.Position].Partial {
			continue
		}
		index, found := byEpisode[step.Episode]
		if !found {
			return s.fail(ctx, row, nil, domain.Problem("INPUT_REVISION_CHANGED", "episode", "结果没有对应的输入样本"))
		}
		if err := worknode.ApplyResult(&snapshot.Samples[index], step, plan.Calls[step.Position]); err != nil {
			return s.fail(ctx, row, nil, err)
		}
	}
	resultID := domain.ID("dataset_")
	err = s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
		if _, err := s.accounts.ResolveWorkspace(tx, row.Subject, row.WorkspaceID); err != nil {
			return err
		}
		if err := s.datasets.CheckWorkflowBinding(tx, row.InputID, snapshot); err != nil {
			return err
		}
		if err := s.datasets.PublishWorkflowResult(tx, resultID, release.Name+" · 运行结果", snapshot); err != nil {
			return err
		}
		now := time.Now().UTC()
		current.EndedAt = &now
		current.ResultID = resultID
		current.Status = runCompleted
		return nil
	})
	if err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	logCompleted(ctx, steps, resultID)
	return nil
}

// stopIfRejected 收束确定的拒绝或依赖故障，数据库错误留给新租约恢复。
func (s *RunService) stopIfRejected(ctx context.Context, row entity.WorkflowRun, step *entity.WorkflowRunStep, err error) error {
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code == "WORKFLOW_LEASE_LOST" {
		return err
	}
	return s.fail(ctx, row, step, err)
}

// fail 结算可判定的失败；无论失败阶段如何，都不创建共享结果。
func (s *RunService) fail(ctx context.Context, row entity.WorkflowRun, step *entity.WorkflowRunStep, cause error) error {
	var problem *domain.Error
	code := "WORKFLOW_FAILED"
	if errors.As(cause, &problem) && problem.Code != "" {
		code = problem.Code
	}
	if step != nil {
		steps, err := s.repo.Work(ctx, row)
		if err != nil {
			return err
		}
		for _, other := range steps {
			if other.Status == runRunning && other.Position != step.Position {
				prior := step.Status
				step.Status = runFailed
				step.Code = code
				err := s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
					current.NextAt = time.Now().UTC()
					return s.repo.UpdateStep(tx, *step, prior)
				})
				if err == nil {
					logging.FromContext(ctx).WarnContext(ctx, "workflow.step_failed", "node_id", step.NodeID, "episode", step.Episode, "code", code)
				}
				return err
			}
		}
	}
	settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), runUpdateBudget)
	defer cancel()
	err := s.repo.Advance(settle, row, func(tx context.Context, current *entity.WorkflowRun) error {
		now := time.Now().UTC()
		current.EndedAt = &now
		current.Status = runFailed
		current.Code = code
		if step == nil {
			return nil
		}
		prior := step.Status
		step.Status = runFailed
		step.Code = code
		return s.repo.UpdateStep(tx, *step, prior)
	})
	if err == nil {
		logger := logging.FromContext(ctx)
		if step != nil {
			logger = logger.With("node_id", step.NodeID, "episode", step.Episode, "step_position", step.Position)
		}
		logger.LogAttrs(ctx, slog.LevelWarn, "workflow.failed", logging.ErrorAttrs(cause)...)
	}
	return err
}
