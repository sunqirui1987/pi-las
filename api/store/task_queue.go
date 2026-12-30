// 本文件从算子任务与工作流运行中统一领取就绪任务，不复制业务状态。
package store

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TaskQueueRepository 复用业务行的调度时钟和租约，所有 worker 通过它领单。
type TaskQueueRepository struct {
	database *Database
}

// NewTaskQueueRepository 注入领取算子任务和工作流运行共用的 GORM 连接。
func NewTaskQueueRepository(database *Database) *TaskQueueRepository {
	return &TaskQueueRepository{database: database}
}

// queueHead 只读取比较队首所需的字段；选定后才读取任务载荷。
type queueHead struct {
	ID      string
	ReadyAt time.Time
}

// Claim 在同一事务中比较两类最早就绪且未被锁定的任务，只续租选中的行。
func (r *TaskQueueRepository) Claim(ctx context.Context, workspace string) (taskqueue.ClaimedTask, error) {
	var claimed taskqueue.ClaimedTask
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		operatorCandidates := db.Model(&entity.OperatorTask{}).
			Where("(lease_until IS NULL OR lease_until <= statement_timestamp())").
			Where("(next_poll_at <= statement_timestamp() OR deadline_at <= statement_timestamp())")
		task, err := readQueueHead(operatorCandidates, workspace, "next_poll_at", "查找可运行算子任务")
		if err != nil {
			return err
		}
		workflowCandidates := db.Model(&entity.WorkflowRun{}).Where("next_at <= statement_timestamp()")
		run, err := readQueueHead(workflowCandidates, workspace, "next_at", "查找可推进工作流")
		if err != nil {
			return err
		}
		// 所有 worker 按相同顺序取行锁。落库后立即释放未选中的候选，执行在事务外。
		switch {
		case run.before(task):
			claimed.Workflow, err = leaseWorkflow(db, workspace, run.ID)
		case task.ID != "":
			claimed.Operator, err = leaseOperator(db, workspace, task.ID)
		}
		return err
	})
	if err != nil {
		return taskqueue.ClaimedTask{}, err
	}
	return claimed, nil
}

// readQueueHead 锁定可运行的队首，不等待另一 worker 正在提交的检查点。
// readyColumn 仅由仓储内部提供固定列名。
func readQueueHead(query *gorm.DB, workspace, readyColumn, operation string) (queueHead, error) {
	var head queueHead
	err := query.Select("id, "+readyColumn+" AS ready_at").
		Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("workspace_id = ? AND status IN ?", workspace, []string{"PENDING", "RUNNING"}).
		Order(readyColumn + ", id").Take(&head).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return queueHead{}, nil
	}
	return head, databaseError(operation, err)
}

// before 按可运行时间排序，时间相同时用任务编号确定顺序。
func (h queueHead) before(other queueHead) bool {
	return h.ID != "" && (other.ID == "" || h.ReadyAt.Before(other.ReadyAt) || h.ReadyAt.Equal(other.ReadyAt) && h.ID < other.ID)
}

// leaseOperator 按已锁定任务的执行预算写租约，保留原派发状态及上游编号。
func leaseOperator(db *gorm.DB, workspace, id string) (*entity.OperatorTask, error) {
	var task entity.OperatorTask
	err := db.Where("workspace_id = ? AND id = ?", workspace, id).Take(&task).Error
	if err != nil {
		return nil, databaseError("读取已锁定算子任务", err)
	}
	duration := operatortask.AttemptLease(task)
	task.LeaseToken = domain.ID("lease_")
	updated := db.Model(&entity.OperatorTask{}).Where("workspace_id = ? AND id = ? AND status = ?", workspace, id, task.Status).
		Updates(map[string]any{
			"status":      "RUNNING",
			"lease_token": task.LeaseToken,
			"lease_until": gorm.Expr("clock_timestamp() + (? * interval '1 millisecond')", duration.Milliseconds()),
		})
	if err := taskUpdate(updated, "保存算子任务租约"); err != nil {
		return nil, err
	}
	task.Status = "RUNNING"
	return &task, nil
}

// leaseWorkflow 以同一数据库时钟写入编排租约；推进后 next_at 恢复为下次运行时间。
func leaseWorkflow(db *gorm.DB, workspace, id string) (*entity.WorkflowRun, error) {
	var run entity.WorkflowRun
	err := db.Where("workspace_id = ? AND id = ?", workspace, id).Take(&run).Error
	if err != nil {
		return nil, databaseError("读取已锁定工作流运行", err)
	}
	run.Lease = domain.ID("lease_")
	updated := db.Model(&entity.WorkflowRun{}).Where("workspace_id = ? AND id = ? AND subject = ? AND status = ?", workspace, id, run.Subject, run.Status).
		Updates(map[string]any{
			"status":  "RUNNING",
			"lease":   run.Lease,
			"next_at": gorm.Expr("clock_timestamp() + (? * interval '1 millisecond')", flowrun.Lease.Milliseconds()),
		})
	if err := workflowWrite(updated, "保存工作流运行租约"); err != nil {
		return nil, err
	}
	run.Status = "RUNNING"
	return &run, nil
}
