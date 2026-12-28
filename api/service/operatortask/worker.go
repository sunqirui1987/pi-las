// 本文件领取独立任务并按已提交的外发检查点接管。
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
)

const (
	taskBudget       = 65 * time.Second
	taskLifetime     = 6 * time.Hour
	taskPollDelay    = 3 * time.Second
	taskLease        = taskBudget + 20*time.Second
	taskSettleBudget = 5 * time.Second
)

// Serve 以单个执行循环领取任务；退出后停止领取并为当前尝试留出结算时间。
func (s *TaskService) Serve(ctx context.Context) {
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := s.ProcessOne(ctx); err != nil && ctx.Err() == nil {
			logging.FromContext(ctx).LogAttrs(ctx, slog.LevelError, "operator.attempt_incomplete", logging.ErrorAttrs(err)...)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ProcessOne 处理至多一条已受理任务，检查点失败留给下一个有效租约裁决。
func (s *TaskService) ProcessOne(ctx context.Context) error {
	claim, cancel := context.WithTimeout(ctx, taskSettleBudget)
	task, err := s.repository.Claim(claim, domain.WorkspaceID, taskLease)
	cancel()
	if err != nil || task == nil {
		return err
	}
	logger := logging.FromContext(ctx).With("task_id", task.ID, "request_id", task.RequestID,
		"workspace_id", task.WorkspaceID, "operator_id", task.OperatorID)
	ctx = logging.WithLogger(ctx, logger)
	logger.InfoContext(ctx, "operator.claimed", "dispatched", task.Dispatched, "resume_upstream", task.UpstreamID != "")
	work, cancel := context.WithTimeout(ctx, taskBudget)
	defer cancel()
	outcome, failure := s.runTask(work, task)
	if ctx.Err() != nil && outcome.upstreamID == "" && outcome.finalize == nil {
		// 关停时保留旧检查点；已收到的编号或已验证的结果仍须尝试保存。
		return nil
	}
	settle, stop := context.WithTimeout(context.WithoutCancel(ctx), taskSettleBudget)
	defer stop()
	if outcome.upstreamID != "" && failure == nil {
		if err := s.repository.SchedulePoll(settle, *task, outcome.upstreamID, taskPollDelay); err != nil {
			return err
		}
		logger.InfoContext(ctx, "operator.poll_scheduled", "resume_upstream", task.UpstreamID != "")
		return nil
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
			return nil
		}
		failure = err
		setTaskFailure(task, failure)
		if err := s.repository.Settle(settle, *task, nil); err != nil {
			logger.LogAttrs(ctx, slog.LevelError, "operator.settlement_failed", logging.ErrorAttrs(err)...)
			return nil
		}
	}
	if failure != nil {
		logger.LogAttrs(ctx, slog.LevelError, "operator.failed", logging.ErrorAttrs(failure)...)
	} else {
		logger.InfoContext(ctx, "operator.completed")
	}
	return nil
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
			task.Message = "无法确认上游请求的结果，未重新发起"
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
			task.Message = "算子输出不符合算子约定"
		}
	}
}

// workResult 记录一次外部操作返回的下次查询编号或本地成功结算动作。
type workResult struct {
	upstreamID string
	// finalize 在终态落库事务中复核授权并记录资格验证结果。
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
	if Purpose(task.Purpose) == workflowTask && entry.Definition.ExternalData != "" {
		return workResult{}, domain.Problem("NO_ALLOWED_ROUTE", "operator_id", "该工作流不允许外发")
	}
	access := func(ctx context.Context) error {
		return s.checkTaskAccess(ctx, *task, entry.Definition.Dependency)
	}
	if err := access(work); err != nil {
		return workResult{}, err
	}
	var output json.RawMessage
	if task.UpstreamID != "" {
		result, err := entry.Implementation.Poll(work, task.UpstreamID)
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
	return workResult{finalize: func(tx context.Context) error {
		if err := access(tx); err != nil {
			return err
		}
		if Purpose(task.Purpose) == TestTask {
			return s.verification.CompleteTest(tx, task.WorkspaceID, task.OperatorID, task.ConnectionRevision, task.ConfigRevision)
		}
		return nil
	}}, nil
}

// submitTask 写入不可重复派发的检查点；外发后只接受明确的结果、失败或编号。
func (s *TaskService) submitTask(ctx context.Context, task *entity.OperatorTask, entry operator.Registration, access func(context.Context) error) (operator.Submission, error) {
	dispatched := false
	external := entry.Definition.ExternalData != ""
	submission, err := entry.Implementation.Submit(ctx, operator.TaskCall{
		Workspace: task.WorkspaceID, ConnectionRevision: task.ConnectionRevision, Input: task.Input,
		BeforeDispatch: func(ctx context.Context) error {
			if dispatched || !external {
				return domain.Problem("FORBIDDEN", "", "该任务不允许再次派发")
			}
			if err := access(ctx); err != nil {
				return err
			}
			if err := s.repository.MarkTaskDispatch(ctx, *task); err != nil {
				return err
			}
			dispatched = true
			logging.FromContext(ctx).InfoContext(ctx, "operator.dispatch_recorded")
			return nil
		},
	})
	if err != nil && !dispatched {
		return operator.Submission{}, err
	}
	if dispatched {
		if errors.Is(err, operator.ErrDispatchFinal) {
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
	return domain.Problem("MODEL_RESULT_UNKNOWN", "", "无法确认上游请求结果")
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
	state, err := s.verification.State(ctx, task.WorkspaceID, task.OperatorID, dependency)
	if err != nil {
		return err
	}
	if dependency.ConfigRevision != task.ConfigRevision || state.Revision != task.ConnectionRevision || (purpose != TestTask && !state.Available) {
		return domain.Problem("NO_ALLOWED_ROUTE", "operator_id", "算子依赖已变化或执行资格不可用")
	}
	return nil
}
