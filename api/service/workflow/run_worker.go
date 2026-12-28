// 本文件推进已受理流程，重启后继续从原算子任务检查点结算。
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
	runLease        = 50 * time.Second
	runUpdateBudget = 5 * time.Second
)

// Serve 只在网关存活时领取任务，退出时保留已提交检查点。
func (s *RunService) Serve(ctx context.Context) {
	ticker := time.NewTicker(tickDelay)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.ProcessOne(ctx); err != nil && ctx.Err() == nil {
			logging.FromContext(ctx).LogAttrs(ctx, slog.LevelError, "workflow.worker_incomplete", logging.ErrorAttrs(err)...)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ProcessOne 只推进一个检查点；未成功提交时下一租约可恢复。
func (s *RunService) ProcessOne(ctx context.Context) error {
	work, cancel := context.WithTimeout(ctx, runWorkBudget)
	defer cancel()
	row, err := s.repo.Claim(work, domain.WorkspaceID, runLease)
	if err != nil || row == nil {
		return err
	}
	logger := logging.FromContext(work).With("request_id", row.RequestID, "workspace_id", row.WorkspaceID,
		"run_id", row.ID, "workflow_id", row.WorkflowID, "workflow_version", row.ReleaseVersion)
	work = logging.WithLogger(work, logger)
	steps, err := s.repo.Work(work, *row)
	if err == nil {
		err = s.advance(work, *row, steps)
	}
	if err != nil && ctx.Err() == nil {
		logger.LogAttrs(work, slog.LevelError, "workflow.advance_incomplete", logging.ErrorAttrs(err)...)
	}
	return nil
}

// advance 根据检查点判定继续原任务、提交新本地任务或发布结果。
func (s *RunService) advance(ctx context.Context, row entity.WorkflowRun, steps []entity.WorkflowRunStep) error {
	if !time.Now().Before(row.DeadlineAt) {
		return s.fail(ctx, row, nil, domain.Problem("TIMEOUT", "", "工作流运行已到期"))
	}
	actor, err := s.accounts.ResolveWorkspace(ctx, row.Subject, row.WorkspaceID)
	if err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	ctx = auth.WithIdentity(ctx, actor)
	var snapshot dataset.ResultSnapshot
	if err := json.Unmarshal(row.Snapshot, &snapshot); err != nil {
		return err
	}
	for _, step := range steps {
		if step.Status != runCompleted {
			return s.advanceStep(ctx, row, step, steps, snapshot)
		}
	}
	return s.publish(ctx, row, steps, snapshot)
}

// advanceStep 只读取现有任务，或在同一事务登记任务与关联编号。
func (s *RunService) advanceStep(ctx context.Context, row entity.WorkflowRun, step entity.WorkflowRunStep, steps []entity.WorkflowRunStep, snapshot dataset.ResultSnapshot) error {
	if step.TaskID != nil {
		return s.pollStep(ctx, row, step)
	}
	text := step.InputText
	if step.Previous > 0 {
		text = steps[step.Previous-1].OutputText
	}
	if !worknode.ValidText(text) {
		return s.fail(ctx, row, &step, domain.Problem("INVALID_INPUT", "", "步骤的输入文本必须在 1 至 80 字以内"))
	}
	payload, err := json.Marshal(text)
	if err != nil {
		return err
	}
	ref := operatortask.TaskRef{OperatorID: step.OperatorID}
	err = s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
		if err := s.datasets.CheckWorkflowBinding(tx, row.InputID, snapshot); err != nil {
			return err
		}
		task, err := s.tasks.SubmitWorkflow(tx, operatortask.TaskSubmit{TaskRef: ref, Data: payload}, row.RequestID)
		if err != nil {
			return err
		}
		step.TaskID = &task.Metadata.ID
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

// pollStep 只读取原算子回执，不重新执行算子。
func (s *RunService) pollStep(ctx context.Context, row entity.WorkflowRun, step entity.WorkflowRunStep) error {
	ref := operatortask.TaskRef{OperatorID: step.OperatorID}
	task, err := s.tasks.PollWorkflow(ctx, operatortask.TaskPoll{TaskRef: ref, ID: *step.TaskID})
	if err != nil {
		return s.stopIfRejected(ctx, row, &step, err)
	}
	switch task.Metadata.Status {
	case runPending, runRunning:
		return s.repo.Advance(ctx, row, func(_ context.Context, current *entity.WorkflowRun) error {
			current.NextAt = time.Now().UTC().Add(tickDelay)
			return nil
		})
	case runCompleted:
		output, err := worknode.DecodeTextResult(task.Data)
		if err != nil {
			return s.fail(ctx, row, &step, err)
		}
		err = s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
			current.NextAt = time.Now().UTC()
			step.Status = runCompleted
			step.OutputText = output
			return s.repo.UpdateStep(tx, step, runRunning)
		})
		if err == nil {
			logging.FromContext(ctx).InfoContext(ctx, "workflow.step_completed", "node_id", step.NodeID, "episode", step.Episode, "task_id", *step.TaskID)
		}
		return err
	default:
		return s.fail(ctx, row, &step, domain.Problem(task.Metadata.Code, "", task.Metadata.Message))
	}
}

// publish 在事务外复核录制，成功后的登记与终态必须在同一事务提交。
func (s *RunService) publish(ctx context.Context, row entity.WorkflowRun, steps []entity.WorkflowRunStep, snapshot dataset.ResultSnapshot) error {
	if err := s.datasets.VerifyWorkflowInput(ctx, row.InputID, snapshot); err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	release, err := s.flows.Get(ctx, row.WorkflowID, row.ReleaseVersion)
	if err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	byEpisode := make(map[int64]int, len(snapshot.Samples))
	for index, sample := range snapshot.Samples {
		byEpisode[sample.Episode.Index] = index
	}
	for _, step := range steps {
		sample := &snapshot.Samples[byEpisode[step.Episode]]
		sample.Annotations = append(sample.Annotations, dataset.Annotation{Node: step.NodeName, Field: step.OutputField, Text: step.OutputText})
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
	logging.FromContext(ctx).InfoContext(ctx, "workflow.completed", "result_dataset_id", resultID)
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
			logger = logger.With("node_id", step.NodeID, "episode", step.Episode)
		}
		logger.LogAttrs(ctx, slog.LevelWarn, "workflow.failed", logging.ErrorAttrs(cause)...)
	}
	return err
}
