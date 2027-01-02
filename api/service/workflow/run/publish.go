// 本文件结算局部回执，或在发布事务中登记整批结果。
package run

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/workflow/artifact"
	"github.com/sunqirui1987/pi-las/api/service/worknode/result"
)

// verifyPublication 在发布事务前遇到存储不可用时，等待一个调度间隔并重读一次原输入。
// 两次都受本次租约预算限制，修订冲突和撤权直接返回，不能重做算子提交或结果写入。
func verifyPublication(ctx context.Context, bindings []dataset.InputRevision, verify func(context.Context, []dataset.InputRevision) error) error {
	err := verify(ctx, bindings)
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != "STORAGE_UNAVAILABLE" || ctx.Err() != nil {
		return err
	}
	logging.FromContext(ctx).LogAttrs(ctx, slog.LevelWarn, "workflow.publication_read_retry", logging.ErrorAttrs(err)...)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(tickDelay):
		return verify(ctx, bindings)
	}
}

// publish 在事务外复核录制，成功后的登记与终态必须在同一事务提交。
func (s *Service) publish(
	ctx context.Context,
	row entity.WorkflowRun,
	steps []entity.WorkflowRunStep,
	plan operatortask.WorkflowSnapshot,
) error {
	snapshot := plan.WorkflowInput
	if err := verifyPublication(ctx, snapshot.Bindings, s.datasets.VerifyWorkflowInput); err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	release, err := s.flows.Release(ctx, row.WorkspaceID, row.WorkflowID, row.ReleaseVersion)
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
		call := plan.Calls[step.Position]
		if call.Mapping.ActionSegments && plan.Actions[step.Episode] != step.NodeID {
			call.Mapping.ActionSegments = false
		}
		if err := result.Apply(&snapshot.Samples[index], step, call); err != nil {
			return s.fail(ctx, row, nil, err)
		}
	}
	prepared, err := s.datasets.PrepareResult(ctx, snapshot.ResultRoot, snapshot.ResultSnapshot)
	if err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	resultID := domain.ID("dataset_")
	err = s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
		if _, err := s.accounts.ResolveWorkspace(tx, row.Subject, row.WorkspaceID); err != nil {
			return err
		}
		if err := s.datasets.CheckWorkflowBinding(tx, snapshot.Bindings); err != nil {
			return err
		}
		if err := s.datasets.PublishWorkflowResult(tx, resultID, release.Name+" · 运行结果", prepared); err != nil {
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

// finishLocal 保存用户私有回执；局部运行不登记共享数据集。
func (s *Service) finishLocal(
	ctx context.Context,
	row entity.WorkflowRun,
	steps []entity.WorkflowRunStep,
	snapshot dataset.WorkflowInput,
) error {
	if err := verifyPublication(ctx, snapshot.Bindings, s.datasets.VerifyWorkflowInput); err != nil {
		return s.stopIfRejected(ctx, row, nil, err)
	}
	err := s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
		if _, err := s.accounts.ResolveWorkspace(tx, row.Subject, row.WorkspaceID); err != nil {
			return err
		}
		if err := s.datasets.CheckWorkflowBinding(tx, snapshot.Bindings); err != nil {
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
		group := artifact.Group(steps, i)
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
