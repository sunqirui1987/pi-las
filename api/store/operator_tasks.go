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

// OperatorTaskRepository 只处理独立算子任务，不访问工作流运行表。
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

// Claim 原子选择并锁定排队任务或租约已到期的任务。
func (r *OperatorTaskRepository) Claim(ctx context.Context, workspace string, duration time.Duration) (*entity.OperatorTask, error) {
	var result *entity.OperatorTask
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		var task entity.OperatorTask
		db := r.database.Session(tx)
		err := db.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("workspace_id = ?", workspace).
			Where("status IN ? AND (lease_until IS NULL OR lease_until <= clock_timestamp())", []string{"PENDING", "RUNNING"}).
			Where("next_poll_at <= clock_timestamp() OR deadline_at <= clock_timestamp()").
			Order("next_poll_at, submitted_at, id").Take(&task).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return databaseError("领取独立算子任务", err)
		}
		task.LeaseToken = domain.ID("lease_")
		updated := db.Model(&entity.OperatorTask{}).Where("workspace_id = ? AND id = ?", workspace, task.ID).
			Updates(map[string]any{
				"status": "RUNNING", "lease_token": task.LeaseToken,
				"lease_until": gorm.Expr("clock_timestamp() + (? * interval '1 millisecond')", duration.Milliseconds()),
			})
		if err := taskUpdate(updated, "保存独立算子任务租约"); err != nil {
			return err
		}
		result = &task
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// MarkTaskDispatch 锁定执行连接修订并以有效租约原子写入一次性派发标记。
func (r *OperatorTaskRepository) MarkTaskDispatch(ctx context.Context, task entity.OperatorTask) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		if task.ConnectionRevision != "" {
			if err := lockModelRevision(r.database.Session(tx), task.WorkspaceID, task.ConnectionRevision); err != nil {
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

// Settle 在有效租约下写终态；附带资格验证失败则回滚这一更新。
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
