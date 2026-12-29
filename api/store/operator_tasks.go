// 本文件使用 PostgreSQL 行锁与有界租约持久化独立算子任务。
package store

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OperatorTaskRepository 持久化算子任务，工作流派发时同时核对运行范围。
type OperatorTaskRepository struct{ database *Database }

// NewOperatorTaskRepository 注入共享事务和已检查的数据库连接。
func NewOperatorTaskRepository(database *Database) *OperatorTaskRepository {
	return &OperatorTaskRepository{database: database}
}

// Create 在幂等事务内保存已校验的固定输入。
func (r *OperatorTaskRepository) Create(ctx context.Context, task entity.OperatorTask) error {
	return databaseError("保存独立算子任务", r.database.Session(ctx).Create(&task).Error)
}

// Find 按调用人、工作空间、用途及算子 ID限定读取。
func (r *OperatorTaskRepository) Find(ctx context.Context, scope operatortask.TaskScope) (entity.OperatorTask, error) {
	var task entity.OperatorTask
	err := r.database.Session(ctx).
		Where("workspace_id = ? AND subject = ? AND purpose = ?", scope.Workspace, scope.Subject, scope.Purpose).
		Where("id = ? AND operator_id = ?", scope.ID, scope.OperatorID).Take(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return task, notFound("task_id")
	}
	return task, databaseError("查询独立算子任务", err)
}

// MarkTaskDispatch 锁定执行连接修订并以有效租约原子写入一次性派发标记。
func (r *OperatorTaskRepository) MarkTaskDispatch(ctx context.Context, task entity.OperatorTask, check func(context.Context) error) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		if check != nil {
			if err := check(tx); err != nil {
				return err
			}
		}
		if task.ConnectionRevision != "" {
			if err := lockConnectionRevision(r.database.Session(tx), task.WorkspaceID, task.ConnectionRevision); err != nil {
				return err
			}
		}
		updated := r.ownedTask(tx, task).Where("NOT dispatched").Update("dispatched", true)
		return taskUpdate(updated, "提交独立算子派发检查点")
	})
}

// SchedulePoll 保存原任务号，并归还租约等待下一次查询；归还之前不能被其他进程领取。
func (r *OperatorTaskRepository) SchedulePoll(ctx context.Context, task entity.OperatorTask, id string, delay time.Duration) error {
	updated := r.ownedTask(ctx, task).Where("dispatched AND upstream_id = ?", task.UpstreamID).
		Updates(map[string]any{
			"upstream_id":  id,
			"next_poll_at": gorm.Expr("clock_timestamp() + (? * interval '1 millisecond')", delay.Milliseconds()),
			"lease_token":  "", "lease_until": nil,
		})
	return taskUpdate(updated, "提交独立算子查询检查点")
}

// Settle 在有效租约下写终态；复核原身份或连接失败则回滚这一更新。
func (r *OperatorTaskRepository) Settle(ctx context.Context, task entity.OperatorTask, finalize func(context.Context) error) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		updated := r.ownedTask(tx, task).Updates(map[string]any{
			"status": task.Status, "output": task.Output, "code": task.Code, "message": task.Message,
			"ended_at": gorm.Expr("clock_timestamp()"), "lease_token": "", "lease_until": nil,
		})
		if err := taskUpdate(updated, "提交独立算子任务终态"); err != nil {
			return err
		}
		if finalize != nil {
			return finalize(tx)
		}
		return nil
	})
}

// ownedTask 使每个后台检查点都拒绝失效或被接管的执行尝试。
func (r *OperatorTaskRepository) ownedTask(ctx context.Context, task entity.OperatorTask) *gorm.DB {
	return r.database.Session(ctx).Model(&entity.OperatorTask{}).
		Where("workspace_id = ? AND id = ? AND status = ?", task.WorkspaceID, task.ID, "RUNNING").
		Where("lease_token = ? AND lease_until > clock_timestamp()", task.LeaseToken)
}

// taskUpdate 把租约失效和数据库故障区分开，禁止假成功。
func taskUpdate(result *gorm.DB, operation string) error {
	if result.Error != nil {
		return databaseError(operation, result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "task_id", "算子任务租约已失效或检查点已写入")
	}
	return nil
}

// WorkflowParent 只允许仍在执行的原任务读取片段；外发检查持共享锁直到标记提交。
func (r *OperatorTaskRepository) WorkflowParent(ctx context.Context, task entity.OperatorTask, lock bool) (entity.WorkflowRun, entity.WorkflowRunStep, error) {
	var row entity.WorkflowRun
	var step entity.WorkflowRunStep
	db := r.database.Session(ctx)
	err := db.Where("workspace_id = ? AND task_id = ? AND operator_id = ? AND status = ?", task.WorkspaceID, task.ID, task.OperatorID, "RUNNING").Take(&step).Error
	if err == nil {
		query := db.Where("workspace_id = ? AND id = ? AND subject = ? AND status = ? AND deadline_at > clock_timestamp()", task.WorkspaceID, step.RunID, task.Subject, "RUNNING")
		if lock {
			query = query.Clauses(clause.Locking{Strength: "SHARE"})
		}
		err = query.Take(&row).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, step, notFound("run_id")
	}
	return row, step, databaseError("复核工作流派发范围", err)
}
