// 本文件持久化运行和节点，用同一事务裁决租约与结果发布。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/execution"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ExecutionRepository 在共享工作空间内保存数据集运行。
type ExecutionRepository struct {
	database *Database
	grants   *KodoRepository
}

// NewExecutionRepository 注入同回执和数据集仓储共用的事务边界。
func NewExecutionRepository(database *Database, grants *KodoRepository) *ExecutionRepository {
	return &ExecutionRepository{database: database, grants: grants}
}

// LockSource 核对固定源及当前读授权，并持有共享锁直至运行完成事务提交。
func (r *ExecutionRepository) LockSource(ctx context.Context, run entity.ExecutionRun) error {
	return r.grants.lockSnapshotLocation(ctx, run.WorkspaceID, run.SnapshotID, "")
}

// Enqueue 原子插入运行与完整计划，失败不会留下部分节点。
func (r *ExecutionRepository) Enqueue(ctx context.Context, run entity.ExecutionRun, steps []entity.ExecutionStep) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		if err := db.Create(&run).Error; err != nil {
			return databaseError("登记数据集运行", err)
		}
		if err := db.Create(&steps).Error; err != nil {
			return databaseError("登记运行节点", err)
		}
		return r.appendTestEvent(tx, run, execution.AcceptedTestEvent(run))
	})
}

// Get 在原调用方式及工作空间内查询；客户和管理员测试另需匹配创建者。
func (r *ExecutionRepository) Get(ctx context.Context, identity auth.Identity, selection execution.Selection, id string) (entity.ExecutionRun, []entity.ExecutionStep, []execution.TestEvent, error) {
	var run entity.ExecutionRun
	var steps []entity.ExecutionStep
	var events []execution.TestEvent
	// 测试回执持共享锁读取，避免终态和最后一条事件来自不同提交。
	read := func(ctx context.Context) error {
		query := r.database.Session(ctx).Where("workspace_id = ? AND id = ? AND source = ?", identity.WorkspaceID, id, identity.Kind)
		if identity.Kind == auth.ClientToken || selection.Kind == execution.TestKind {
			query = query.Where("created_by = ?", identity.Subject)
		}
		switch selection.Kind {
		case execution.WorkflowKind:
			query = query.Where("kind = ? AND workflow_id = ?", selection.Kind, selection.ID)
		case execution.TestKind:
			query = query.Clauses(clause.Locking{Strength: "SHARE"}).
				Where("kind = ? AND operator_id = ? AND operator_version = ?", selection.Kind, selection.ID, selection.Version)
		default:
			query = query.Where("kind IN ?", []string{execution.WorkflowKind, execution.OperatorKind})
		}
		if err := query.Take(&run).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return notFound("run_id")
		} else if err != nil {
			return databaseError("查询运行", err)
		}
		var err error
		steps, err = r.Steps(ctx, run)
		if err != nil || selection.Kind != execution.TestKind {
			return err
		}
		events, err = r.testEvents(ctx, run)
		return err
	}
	var err error
	if selection.Kind == execution.TestKind {
		err = r.database.Transaction(ctx, read)
	} else {
		err = read(ctx)
	}
	return run, steps, events, err
}

// History 只返回共享工作流最近二十条控制台运行。
func (r *ExecutionRepository) History(ctx context.Context, workspace, workflowID string) ([]entity.ExecutionRun, error) {
	rows := []entity.ExecutionRun{}
	err := r.database.Session(ctx).Where("workspace_id = ? AND workflow_id = ? AND source = ? AND kind = ?", workspace, workflowID, auth.ConsoleSession, execution.WorkflowKind).
		Order("created_at DESC, id DESC").Limit(20).Find(&rows).Error
	if err != nil {
		return nil, databaseError("查询工作流运行历史", err)
	}
	return rows, nil
}

// Steps 按固定位置读节点，不从变化后的工作流草稿重建执行计划。
func (r *ExecutionRepository) Steps(ctx context.Context, run entity.ExecutionRun) ([]entity.ExecutionStep, error) {
	steps := []entity.ExecutionStep{}
	if err := r.database.Session(ctx).Where("workspace_id = ? AND run_id = ?", run.WorkspaceID, run.ID).
		Order("position ASC").Find(&steps).Error; err != nil {
		return nil, databaseError("查询运行节点", err)
	}
	return steps, nil
}

// Claim 用行锁领取排队或租约过期任务；每次领取分配新的隔离令牌。
func (r *ExecutionRepository) Claim(ctx context.Context, lease time.Duration) (*entity.ExecutionRun, error) {
	var run entity.ExecutionRun
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		query := db.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("workspace_id = ? AND (status = ? OR (status = ? AND lease_until <= CURRENT_TIMESTAMP))", domain.WorkspaceID, execution.Queued, execution.Running).
			Order("created_at ASC, id ASC")
		if err := query.Take(&run).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		} else if err != nil {
			return databaseError("领取数据集运行", err)
		}
		event := execution.EventClaimed
		if run.Status == execution.Running {
			event = execution.EventReclaimed
		}
		token := domain.ID("lease_")
		until := time.Now().UTC().Add(lease)
		result := db.Model(&entity.ExecutionRun{}).Where("workspace_id = ? AND id = ?", run.WorkspaceID, run.ID).
			Updates(map[string]any{"status": execution.Running, "lease_token": token, "lease_until": until})
		if err := executionUpdated(result); err != nil {
			return err
		}
		run.Status = execution.Running
		run.LeaseToken = &token
		run.LeaseUntil = &until
		return r.appendTestEvent(tx, run, execution.TestEvent{Code: event})
	})
	if err != nil || run.ID == "" {
		return nil, err
	}
	return &run, nil
}

// MoveStep 原子检查租约和原节点状态，再记录节点开始或已验证的阶段产物。
func (r *ExecutionRepository) MoveStep(ctx context.Context, run entity.ExecutionRun, position int, from, to string, stage json.RawMessage) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		if err := r.lockExecutionLease(tx, run); err != nil {
			return err
		}
		result := r.database.Session(tx).Model(&entity.ExecutionStep{}).
			Where("workspace_id = ? AND run_id = ? AND position = ? AND status = ?", run.WorkspaceID, run.ID, position, from).
			Updates(map[string]any{"status": to, "stage": stage})
		return executionUpdated(result)
	})
}

// MarkDispatch 在发送前复核租约和连接修订，并持久化节点曾尝试外发。
func (r *ExecutionRepository) MarkDispatch(ctx context.Context, run entity.ExecutionRun, position int, revision string, episode *int64) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		if err := r.lockExecutionLease(tx, run); err != nil {
			return err
		}
		db := r.database.Session(tx)
		if err := lockModelRevision(db, run.WorkspaceID, revision); err != nil {
			return err
		}
		result := db.Model(&entity.ExecutionStep{}).
			Where("workspace_id = ? AND run_id = ? AND position = ? AND status = ?", run.WorkspaceID, run.ID, position, execution.Running).
			Update("dispatch_started", true)
		if err := executionUpdated(result); err != nil {
			return err
		}
		return r.appendTestEvent(tx, run, execution.TestEvent{Code: execution.EventModelDispatch, Episode: episode})
	})
}

// Finish 与结果发布共享事务；租约失效或发布失败时不改变终态。
func (r *ExecutionRepository) Finish(ctx context.Context, run entity.ExecutionRun, output, failure json.RawMessage, publish func(context.Context) error) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		if err := r.lockExecutionLease(tx, run); err != nil {
			return err
		}
		if publish != nil {
			if err := publish(tx); err != nil {
				return err
			}
		}
		db := r.database.Session(tx)
		status := execution.Succeeded
		event := execution.EventSucceeded
		if len(failure) > 0 {
			status = execution.Failed
			event = execution.EventFailed
			for from, to := range map[string]string{execution.Running: execution.Failed, execution.Queued: execution.Skipped} {
				if err := db.Model(&entity.ExecutionStep{}).Where("workspace_id = ? AND run_id = ? AND status = ?", run.WorkspaceID, run.ID, from).
					Update("status", to).Error; err != nil {
					return databaseError("结算未完成的运行节点", err)
				}
			}
		}
		result := r.leasedExecution(tx, run).Updates(map[string]any{
			"status": status, "output": output, "failure": failure, "lease_token": nil, "lease_until": nil,
		})
		if err := executionUpdated(result); err != nil {
			return err
		}
		return r.appendTestEvent(tx, run, execution.TestEvent{Code: event})
	})
}

// lockExecutionLease 持有运行行锁直到状态和结果一并提交。
func (r *ExecutionRepository) lockExecutionLease(ctx context.Context, run entity.ExecutionRun) error {
	var locked entity.ExecutionRun
	err := r.leasedExecution(ctx, run).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&locked).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return execution.ErrLeaseLost
	}
	if err != nil {
		return databaseError("锁定运行租约", err)
	}
	return nil
}

// leasedExecution 始终限定工作空间、运行、活动令牌和数据库时钟下的期限。
func (r *ExecutionRepository) leasedExecution(ctx context.Context, run entity.ExecutionRun) *gorm.DB {
	return r.database.Session(ctx).Model(&entity.ExecutionRun{}).
		Where("workspace_id = ? AND id = ? AND status = ? AND lease_token = ? AND lease_until > CURRENT_TIMESTAMP", run.WorkspaceID, run.ID, execution.Running, run.LeaseToken)
}

// executionUpdated 不将过期租约的零行更新报告为成功。
func executionUpdated(result *gorm.DB) error {
	if result.Error != nil {
		return databaseError("更新数据集运行", result.Error)
	}
	if result.RowsAffected != 1 {
		return execution.ErrLeaseLost
	}
	return nil
}
