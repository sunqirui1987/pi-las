// 本文件执行已领取的算子任务，并按已提交的外发检查点恢复。
package operatortask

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
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

const (
	modelBudget = modelconnection.RequestTimeout + 15*time.Second
	// DrainTimeout 覆盖最长一次派发和独立结算，并留出协程退出时间。
	DrainTimeout     = modelBudget + taskSettleBudget + 10*time.Second
	taskBudget       = 65 * time.Second
	taskLifetime     = 6 * time.Hour
	taskPollDelay    = 3 * time.Second
	taskLeaseMargin  = 20 * time.Second
	taskSettleBudget = 5 * time.Second
)

// attemptBudget 为首次模型提交留出完整的响应等待时间，以及外发前校验和结果处理时间。
func attemptBudget(task entity.OperatorTask) time.Duration {
	if task.ConnectionRevision != "" && !task.Dispatched {
		return modelBudget
	}
	return taskBudget
}

// AttemptLease 返回本次尝试所需的租期，覆盖执行预算及独立结算窗口。
func AttemptLease(task entity.OperatorTask) time.Duration {
	return attemptBudget(task) + taskLeaseMargin
}

// RunClaimed 推进一条已领取的算子任务；检查点写入失败时保留租约供接管。
func (s *TaskService) RunClaimed(ctx context.Context, task *entity.OperatorTask) {
	logger := logging.FromContext(ctx).With("task_id", task.ID, "request_id", task.RequestID,
		"workspace_id", task.WorkspaceID, "operator_id", task.OperatorID)
	ctx = logging.WithLogger(ctx, logger)
	started := time.Now()
	budget := attemptBudget(*task)
	claimLevel := slog.LevelInfo
	if task.UpstreamID != "" {
		// 已有上游编号时只查询原任务，避免每次例行续查都输出领取日志。
		claimLevel = slog.LevelDebug
	}
	logger.Log(ctx, claimLevel, "operator.claimed", "dispatched", task.Dispatched, "resume_upstream", task.UpstreamID != "", "budget_ms", budget.Milliseconds())
	work, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	outcome, failure := s.runTask(work, task)
	recoverable := !task.Dispatched || task.UpstreamID != ""
	if ctx.Err() != nil && recoverable && outcome.upstreamID == "" && outcome.finalize == nil {
		// 准备和轮询可接管。首次派发的成功、失败及编号都必须在退出前尝试保存。
		return
	}
	settle, stop := context.WithTimeout(context.WithoutCancel(ctx), taskSettleBudget)
	defer stop()
	if outcome.upstreamID != "" && failure == nil {
		if err := s.repository.SchedulePoll(settle, *task, outcome.upstreamID, taskPollDelay); err != nil {
			logger.LogAttrs(ctx, slog.LevelError, "operator.settlement_failed", logging.ErrorAttrs(err)...)
			return
		}
		// 首次保存上游编号需要可见；例行重新排期只留诊断日志。
		logger.Log(ctx, claimLevel, "operator.poll_scheduled", "resume_upstream", task.UpstreamID != "")
		return
	}
	finalize := outcome.finalize
	if failure != nil {
		setTaskFailure(task, failure)
		finalize = nil
	}
	if err := s.repository.Settle(settle, *task, finalize); err != nil {
		var problem *domain.Error
		if finalize == nil || !errors.As(err, &problem) || (problem.Code != "FORBIDDEN" && problem.Code != "NO_ALLOWED_ROUTE" && problem.Code != "UNAUTHENTICATED") {
			logger.LogAttrs(ctx, slog.LevelError, "operator.settlement_failed", logging.ErrorAttrs(err)...)
			return
		}
		failure = err
		setTaskFailure(task, failure)
		if err := s.repository.Settle(settle, *task, nil); err != nil {
			logger.LogAttrs(ctx, slog.LevelError, "operator.settlement_failed", logging.ErrorAttrs(err)...)
			return
		}
	}
	if failure != nil {
		attrs := append(logging.ErrorAttrs(failure), slog.Int64("duration_ms", time.Since(started).Milliseconds()))
		logger.LogAttrs(ctx, slog.LevelError, "operator.failed", attrs...)
	} else {
		logger.InfoContext(ctx, "operator.completed", "duration_ms", time.Since(started).Milliseconds(), "output_bytes", len(task.Output))
	}
}

// setTaskFailure 持久化少量可公开的故障分类，不保留供应商错误正文。
func setTaskFailure(task *entity.OperatorTask, err error) {
	task.Status = taskFailed
	task.Output = nil
	task.Code = "OPERATOR_FAILED"
	task.Message = "算子未能完成本次任务"
	if errors.Is(err, context.DeadlineExceeded) && !isUnknownResult(err) {
		task.Status = taskTimeout
		task.Code = "TIMEOUT"
		task.Message = "算子任务执行超时"
		return
	}
	var problem *domain.Error
	if errors.As(err, &problem) {
		switch problem.Code {
		case "MODEL_RESULT_UNKNOWN":
			task.Code = problem.Code
			task.Message = problem.Message
		case "UPSTREAM_TIMEOUT":
			task.Status = taskTimeout
			task.Code = "TIMEOUT"
			task.Message = "上游算子执行超时"
		case "FORBIDDEN", "NO_ALLOWED_ROUTE", "UNAUTHENTICATED":
			task.Code = "NO_ALLOWED_ROUTE"
			task.Message = "任务的调用身份或连接已不可用"
			if problem.Field == "video_url" {
				task.Message = problem.Message
			}
		case "OPERATOR_FAILED":
			// 实现只把可公开的诊断包装为 domain.Error；上游响应正文不落回执。
			task.Message = problem.Message
		case "OPERATOR_OUTPUT_INVALID":
			task.Code = problem.Code
			task.Message = problem.Message
		}
	}
}

// workResult 记录一次外部操作返回的下次查询编号或本地成功结算动作。
type workResult struct {
	upstreamID string
	// finalize 在终态落库事务中复核原操作人和固定的连接修订。
	finalize func(context.Context) error
}

// runTask 每次领取只做一次实现层 Submit 或 Poll；下次查询由数据库调度。
func (s *TaskService) runTask(ctx context.Context, task *entity.OperatorTask) (workResult, error) {
	if task.Dispatched && task.UpstreamID == "" {
		return workResult{}, unknownTaskResult()
	}
	if !time.Now().Before(task.DeadlineAt) {
		return workResult{}, context.DeadlineExceeded
	}
	work, cancel := context.WithDeadline(ctx, task.DeadlineAt)
	defer cancel()
	entry, err := s.catalog.Lookup(work, task.WorkspaceID, task.OperatorID)
	if err != nil {
		return workResult{}, err
	}
	access := func(ctx context.Context) error {
		return s.checkTaskAccess(ctx, *task, entry.Definition.Dependency)
	}
	if err := access(work); err != nil {
		return workResult{}, err
	}
	var output json.RawMessage
	if task.UpstreamID != "" {
		result, err := entry.Implementation.Poll(work, operator.PollCall{
			Workspace:          task.WorkspaceID,
			ConnectionRevision: task.ConnectionRevision,
			UpstreamID:         task.UpstreamID,
		})
		if err != nil {
			if errors.Is(err, operator.ErrPollRetry) {
				logging.FromContext(ctx).LogAttrs(ctx, slog.LevelWarn, "operator.poll_retry", logging.ErrorAttrs(err)...)
				return workResult{upstreamID: task.UpstreamID}, nil
			}
			return workResult{}, err
		}
		if result.Pending {
			return workResult{upstreamID: task.UpstreamID}, nil
		}
		output = result.Output
	} else {
		submission, err := s.submitTask(work, task, entry, access)
		if err != nil {
			return workResult{}, err
		}
		if submission.UpstreamID != "" {
			return workResult{upstreamID: submission.UpstreamID}, nil
		}
		output = submission.Output
	}
	if err := validateTaskData(output); err != nil {
		return workResult{}, domain.Problem("OPERATOR_OUTPUT_INVALID", "data", "输出未通过 JSON 结果校验")
	}
	task.Status = taskCompleted
	task.Output = output
	task.Code = "0"
	return workResult{finalize: access}, nil
}

// submitTask 写入不可重复派发的检查点；外发后只接受明确的结果、失败或编号。
func (s *TaskService) submitTask(ctx context.Context, task *entity.OperatorTask, entry operator.Registration, access func(context.Context) error) (operator.Submission, error) {
	external := entry.Definition.ExternalData != ""
	logging.FromContext(ctx).InfoContext(ctx, "operator.execution_started", "external", external)
	var clip []byte
	var duration float64
	var check func(context.Context) error
	if Purpose(task.Purpose) == WorkflowTask {
		var err error
		clip, duration, err = s.workflowInput(ctx, *task, entry.Definition, false)
		if err != nil {
			return operator.Submission{}, err
		}
		check = func(tx context.Context) error {
			_, _, err := s.workflowInput(tx, *task, entry.Definition, true)
			return err
		}
	}
	// runTask 已将截止时间限定为本次尝试和任务总时限中的较早者。
	// 准备期间跟随网关取消，进入不可重复派发的临界区后仅受原截止时间约束。
	deadline, _ := ctx.Deadline()
	submit, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
	defer cancel()
	stopCancellation := context.AfterFunc(ctx, cancel)
	defer stopCancellation()
	submission, err := entry.Implementation.Submit(submit, operator.TaskCall{
		EpisodeClip: clip, ClipSeconds: duration,
		Workspace: task.WorkspaceID, ConnectionRevision: task.ConnectionRevision, Input: task.Input,
		BeforeDispatch: func(dispatch context.Context) error {
			if task.Dispatched || !external {
				return domain.Problem("FORBIDDEN", "", "该任务不允许再次派发")
			}
			if err := access(dispatch); err != nil {
				return err
			}
			stopCancellation()
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := s.repository.MarkTaskDispatch(dispatch, *task, check); err != nil {
				return err
			}
			task.Dispatched = true
			logging.FromContext(ctx).InfoContext(ctx, "operator.dispatch_recorded")
			return nil
		},
	})
	if err != nil && !task.Dispatched {
		return operator.Submission{}, err
	}
	if task.Dispatched {
		if errors.Is(err, operator.ErrDispatchFinal) || isUnknownResult(err) {
			return operator.Submission{}, err
		}
		known := submission.Output != nil && submission.UpstreamID == "" ||
			submission.Output == nil && operator.ValidIdentifier(submission.UpstreamID)
		if err != nil || !known {
			return operator.Submission{}, errors.Join(unknownTaskResult(), err)
		}
	} else if external || submission.UpstreamID != "" {
		return operator.Submission{}, domain.Problem("OPERATOR_FAILED", "", "实现没有提供有效的提交结果")
	}
	return submission, nil
}

// isUnknownResult 优先报告可能已外发的任务，即使网络因超时中断。
func isUnknownResult(err error) bool {
	var problem *domain.Error
	return errors.As(err, &problem) && problem.Code == "MODEL_RESULT_UNKNOWN"
}

// unknownTaskResult 禁止用一个新远端任务替代结果不明的原派发。
func unknownTaskResult() error {
	return domain.Problem("MODEL_RESULT_UNKNOWN", "", "无法确认上游请求的结果，未重新发起")
}

// checkTaskAccess 复核原身份和当次固定的依赖修订。
func (s *TaskService) checkTaskAccess(ctx context.Context, task entity.OperatorTask, dependency operator.Dependency) error {
	var actor auth.Identity
	var err error
	purpose := Purpose(task.Purpose)
	if purpose == ClientTask {
		actor, err = s.tokens.ResolveToken(ctx, task.Subject, task.WorkspaceID)
	} else {
		actor, err = s.accounts.ResolveWorkspace(ctx, task.Subject, task.WorkspaceID)
	}
	if err != nil {
		return err
	}
	if _, err := AuthorizeTask(auth.WithIdentity(ctx, actor), purpose); err != nil {
		return err
	}
	state, err := s.executionBinding(ctx, task.WorkspaceID, dependency)
	if err != nil {
		return err
	}
	if dependency.ConfigRevision != task.ConfigRevision || state.Revision != task.ConnectionRevision {
		return domain.Problem("NO_ALLOWED_ROUTE", "operator_id", "算子依赖已变化，请重新提交")
	}
	return nil
}
