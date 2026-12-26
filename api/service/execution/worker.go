// 本文件消费已持久化的数据集运行；恢复仅复用经过验证的阶段。
package execution

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

const (
	runLease   = 5 * time.Minute
	runTimeout = 4 * time.Minute
	runPoll    = time.Second
)

// Serve 消费运行直到关闭；尚未结算的节点留待租约恢复。
func (s *Service) Serve(ctx context.Context) {
	ticker := time.NewTicker(runPoll)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.ProcessNext(ctx); err != nil && ctx.Err() == nil && !errors.Is(err, ErrLeaseLost) {
			slog.Error("数据集运行未能提交状态")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ProcessNext 领取至多一项运行；外部操作的总预算小于租约。
func (s *Service) ProcessNext(ctx context.Context) error {
	run, err := s.repository.Claim(ctx, runLease)
	if err != nil || run == nil {
		return err
	}
	work, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	return s.execute(work, ctx, *run)
}

// execute 跳过已确认的节点，并在成功后原子提交最终结果和运行状态。
func (s *Service) execute(work, settle context.Context, run entity.ExecutionRun) error {
	steps, err := s.repository.Steps(work, run)
	if err != nil {
		return err
	}
	// 先确认有没有未结算的派发。无论当前配置如何，都不能重发这个节点。
	for _, step := range steps {
		if step.Status == Running {
			return s.fail(settle, run, step, unknownResult(step))
		}
	}
	ctx, err := s.authorizedContext(work, run)
	if err != nil {
		return s.fail(settle, run, entity.ExecutionStep{}, err)
	}
	var target dataset.TargetPin
	if err := json.Unmarshal(run.Target, &target); err != nil || target.DatasetID != run.TargetID || len(steps) == 0 || run.LeaseToken == nil {
		return s.fail(settle, run, entity.ExecutionStep{}, domain.Problem("INTERNAL_ERROR", "", "固定运行计划无效"))
	}
	check := func(ctx context.Context) error {
		return s.checkAccess(ctx, run, target)
	}
	var stage dataset.RunOutput
	for _, step := range steps {
		if step.Status == Succeeded {
			var restored dataset.RunOutput
			if err := json.Unmarshal(step.Stage, &restored); err != nil || restored.Dataset.ID == "" || restored.Target != target {
				return s.fail(settle, run, step, domain.Problem("INTERNAL_ERROR", "", "运行阶段结果无效"))
			}
			stage = restored
			continue
		}
		if step.Status != Queued {
			return s.fail(settle, run, step, domain.Problem("INTERNAL_ERROR", "", "运行节点状态无效"))
		}
		next, businessErr, checkpointErr := s.executeStep(ctx, run, target, step, stage, check)
		if checkpointErr != nil {
			return checkpointErr
		}
		if businessErr != nil {
			return s.fail(settle, run, step, businessErr)
		}
		stage = next
	}
	if err := check(ctx); err != nil {
		return s.fail(settle, run, entity.ExecutionStep{}, err)
	}
	snapshot, _, err := s.data.ReadStaged(ctx, stage)
	if err != nil {
		return s.fail(settle, run, entity.ExecutionStep{}, err)
	}
	// 发布使用刚从原尝试目录回读验证的快照，数据库不负责补齐位置。
	stage.Snapshot = snapshot
	return s.finish(ctx, settle, run, stage)
}

// executeStep 先校验输入与目标，再记录外发标记并调用固定服务。
// 业务错误由调用方结算；检查点错误保留原状态，交由租约恢复。
func (s *Service) executeStep(ctx context.Context, run entity.ExecutionRun, target dataset.TargetPin, step entity.ExecutionStep, stage dataset.RunOutput, check func(context.Context) error) (dataset.RunOutput, error, error) {
	var config operator.InvocationConfig
	if err := json.Unmarshal(step.Config, &config); err != nil {
		return dataset.RunOutput{}, domain.Problem("INTERNAL_ERROR", "", "固定算子配置无效"), nil
	}
	executor, err := s.executor(config.Kind)
	if err != nil {
		return dataset.RunOutput{}, err, nil
	}
	snapshot, bundle, err := s.readInput(ctx, run.SnapshotID, stage)
	if err != nil {
		return dataset.RunOutput{}, err, nil
	}
	if err := check(ctx); err != nil {
		return dataset.RunOutput{}, err, nil
	}
	if err := s.repository.MoveStep(ctx, run, step.Position, Queued, Running, nil); err != nil {
		return dataset.RunOutput{}, nil, err
	}
	output, err := executor.ExecuteOperator(ctx, OperatorCall{
		RequestID:  step.RequestID,
		OperatorID: step.OperatorID,
		Version:    step.Version,
		Config:     config,
		Snapshot:   snapshot,
		Input:      bundle,
		Recheck:    check,
	})
	if err != nil {
		return dataset.RunOutput{}, err, nil
	}
	if err := check(ctx); err != nil {
		return dataset.RunOutput{}, err, nil
	}
	next, err := s.data.Write(ctx, target, domain.ID("out_"), *run.LeaseToken, output)
	if err != nil {
		return dataset.RunOutput{}, err, nil
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return dataset.RunOutput{}, nil, err
	}
	if err := s.repository.MoveStep(ctx, run, step.Position, Running, Succeeded, encoded); err != nil {
		return dataset.RunOutput{}, nil, err
	}
	return next, nil, nil
}

// readInput 首个算子读取完整源快照，后续算子读取前一阶段的写回结果。
func (s *Service) readInput(ctx context.Context, snapshotID string, stage dataset.RunOutput) (dataset.Snapshot, dataset.Bundle, error) {
	if stage.Dataset.ID == "" {
		return s.data.ReadSnapshot(ctx, snapshotID)
	}
	return s.data.ReadStaged(ctx, stage)
}

// authorizedContext 依据持久化的身份重新核对执行动作，不依赖已失效的请求上下文。
func (s *Service) authorizedContext(ctx context.Context, run entity.ExecutionRun) (context.Context, error) {
	var identity auth.Identity
	var err error
	switch auth.Kind(run.Source) {
	case auth.ProjectToken:
		identity, err = s.tokens.ResolveToken(ctx, run.CreatedBy, run.Project)
	case auth.ConsoleSession:
		identity, err = s.workspace.ResolveWorkspace(ctx, run.CreatedBy, run.Project)
	default:
		return ctx, domain.Problem("FORBIDDEN", "", "运行身份无效")
	}
	if err != nil {
		return ctx, err
	}
	if _, err := Authorize(auth.WithIdentity(ctx, identity), run.Kind); err != nil {
		return ctx, err
	}
	return readContext(ctx, identity), nil
}

// checkAccess 在每次外发、写回和发布之前核对凭证及固定位置。
func (s *Service) checkAccess(ctx context.Context, run entity.ExecutionRun, target dataset.TargetPin) error {
	ctx, err := s.authorizedContext(ctx, run)
	if err != nil {
		return err
	}
	actual, err := s.data.Target(ctx, run.TargetID)
	if err != nil {
		return err
	}
	if actual != target {
		return domain.Problem("NO_ALLOWED_ROUTE", "target_dataset_id", "已固定的结果目标不再可用")
	}
	return s.data.RecheckSource(ctx, run.SnapshotID)
}

// finish 只在持有原租约时发布最后一份结果；对象操作已在事务外结束。
func (s *Service) finish(ctx, settle context.Context, run entity.ExecutionRun, stage dataset.RunOutput) error {
	reference := dataset.DatasetReference{DatasetID: stage.Dataset.ID, SnapshotID: stage.Snapshot.ID, Format: stage.Dataset.Format, EpisodeCount: len(stage.Snapshot.Members)}
	encoded, err := json.Marshal(reference)
	if err != nil {
		return err
	}
	err = s.repository.Finish(ctx, run, encoded, nil, func(tx context.Context) error {
		authorized, err := s.authorizedContext(tx, run)
		if err != nil {
			return err
		}
		if err := s.repository.LockSource(authorized, run); err != nil {
			return err
		}
		if run.Kind == TestKind {
			if err := s.data.ConfirmTarget(authorized, stage.Target); err != nil {
				return err
			}
			return s.directory.Activate(authorized, run.Project, run.OperatorID, run.OperatorVersion)
		}
		return s.data.Publish(authorized, stage)
	})
	var problem *domain.Error
	if errors.As(err, &problem) && problem.Code != "INTERNAL_ERROR" {
		return s.fail(settle, run, entity.ExecutionStep{}, err)
	}
	return err
}

// fail 仅保存安全错误和节点定位；关停时保留检查点供重启处理。
func (s *Service) fail(ctx context.Context, run entity.ExecutionRun, step entity.ExecutionStep, err error) error {
	if ctx.Err() != nil || errors.Is(err, ErrLeaseLost) {
		return err
	}
	var problem *domain.Error
	if errors.Is(err, context.DeadlineExceeded) {
		problem = domain.Problem("RUN_TIMEOUT", "", "运行超出处理时限")
	} else if !errors.As(err, &problem) {
		problem = domain.Problem("INTERNAL_ERROR", "", "无法完成数据集运行")
	}
	failure := *problem
	failure.NodeID = step.NodeID
	failure.RequestID = step.RequestID
	if failure.RequestID == "" {
		failure.RequestID = domain.ID("req_")
	}
	encoded, err := json.Marshal(failure)
	if err != nil {
		return err
	}
	return s.repository.Finish(ctx, run, nil, encoded, nil)
}

// unknownResult 区分两种外部服务，避免恢复时将外部调用误判为未执行。
func unknownResult(step entity.ExecutionStep) error {
	var config operator.InvocationConfig
	if json.Unmarshal(step.Config, &config) == nil && config.Kind == operator.ManagedAgentKind {
		return domain.Problem("MODEL_RESULT_UNKNOWN", "", "无法确认模型结果，未重新发送")
	}
	return domain.Problem("OPERATOR_RESULT_UNKNOWN", "", "无法确认算子结果，未重新发送")
}
