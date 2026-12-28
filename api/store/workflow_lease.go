// 本文件用 PostgreSQL 行锁和租约保证编排的故障接管。
package store

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Claim 用下次运行时间兼作租约过期时间，跳过正在被其他进程推进的行。
func (r *WorkflowRunRepository) Claim(ctx context.Context, workspace string, lease time.Duration) (*entity.WorkflowRun, error) {
	var claimed *entity.WorkflowRun
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		now := time.Now().UTC()
		var row entity.WorkflowRun
		query := r.database.Session(tx).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("workspace_id = ? AND status IN ? AND next_at <= ?", workspace, []string{"PENDING", "RUNNING"}, now)
		err := query.Order("next_at, id").Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return databaseError("领取工作流运行", err)
		}
		token := domain.ID("lease_")
		result := r.runRow(tx, row).Where("status = ? AND next_at <= ?", row.Status, now).
			Updates(map[string]any{"status": "RUNNING", "lease": token, "next_at": now.Add(lease)})
		if err := workflowWrite(result, "登记工作流租约"); err != nil {
			return err
		}
		row.Status = "RUNNING"
		row.Lease = token
		claimed = &row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

// Advance 先锁定有效租约，再原子推进子任务、步骤和运行状态。
func (r *WorkflowRunRepository) Advance(ctx context.Context, row entity.WorkflowRun, change func(context.Context, *entity.WorkflowRun) error) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		var current entity.WorkflowRun
		err := r.activeRun(tx, row).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return workflowLeaseLost()
		}
		if err != nil {
			return databaseError("核对工作流租约", err)
		}
		if err := change(tx, &current); err != nil {
			return err
		}
		result := r.activeRun(tx, row).Updates(map[string]any{"status": current.Status, "code": current.Code,
			"ended_at": current.EndedAt, "next_at": current.NextAt, "lease": "", "result_id": current.ResultID})
		return workflowWrite(result, "推进工作流运行")
	})
}

// UpdateStep 只从指定原状态变更步骤，拒绝重复关联任务和重复结算。
func (r *WorkflowRunRepository) UpdateStep(ctx context.Context, step entity.WorkflowRunStep, prior string) error {
	if !r.database.InTransaction(ctx) {
		return errors.New("工作流步骤变更需要编排事务")
	}
	result := r.database.Session(ctx).Model(&entity.WorkflowRunStep{}).
		Where("workspace_id = ? AND run_id = ? AND position = ? AND status = ?", step.WorkspaceID, step.RunID, step.Position, prior).
		Updates(map[string]any{"status": step.Status, "code": step.Code, "task_id": step.TaskID, "output_text": step.OutputText})
	return workflowWrite(result, "保存工作流步骤检查点")
}

// runRow 始终用范围和资源编号约束后台写入。
func (r *WorkflowRunRepository) runRow(ctx context.Context, row entity.WorkflowRun) *gorm.DB {
	return r.database.Session(ctx).Model(&entity.WorkflowRun{}).Where("workspace_id = ? AND id = ? AND subject = ?", row.WorkspaceID, row.ID, row.Subject)
}

// activeRun 阻止失效或已被替换的 worker 覆盖有效检查点。
func (r *WorkflowRunRepository) activeRun(ctx context.Context, row entity.WorkflowRun) *gorm.DB {
	return r.runRow(ctx, row).Where("status = ? AND lease = ? AND next_at > ?", "RUNNING", row.Lease, time.Now().UTC())
}

// workflowWrite 区分失效写入与真正的数据库故障。
func workflowWrite(result *gorm.DB, operation string) error {
	if result.Error != nil {
		return databaseError(operation, result.Error)
	}
	if result.RowsAffected != 1 {
		return workflowLeaseLost()
	}
	return nil
}

// workflowLeaseLost 留给新 worker 推进已持久化的状态。
func workflowLeaseLost() error {
	return domain.Problem("WORKFLOW_LEASE_LOST", "run_id", "运行检查点已由其他执行器接管")
}
