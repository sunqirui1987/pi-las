// 本文件追加独立测试的有序诊断，与运行租约共享事务边界。
package store

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/execution"
	"gorm.io/gorm"
)

// AppendTestEvent 只允许持有有效租约的 worker 追加测试诊断。
func (r *ExecutionRepository) AppendTestEvent(ctx context.Context, run entity.ExecutionRun, event execution.TestEvent) error {
	if run.Kind != execution.TestKind {
		return nil
	}
	return r.database.Transaction(ctx, func(tx context.Context) error {
		if err := r.lockExecutionLease(tx, run); err != nil {
			return err
		}
		return r.appendTestEvent(tx, run, event)
	})
}

// appendTestEvent 由已锁住运行行的事务调用；受理事务则独占尚未提交的运行。
func (r *ExecutionRepository) appendTestEvent(ctx context.Context, run entity.ExecutionRun, event execution.TestEvent) error {
	if run.Kind != execution.TestKind {
		return nil
	}
	db := r.database.Session(ctx)
	if event.Sequence == 0 {
		var last entity.ExecutionEvent
		err := db.Select("sequence").Where("workspace_id = ? AND run_id = ?", run.WorkspaceID, run.ID).
			Order("sequence DESC").Take(&last).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return databaseError("取得测试事件序号", err)
		}
		event.Sequence = last.Sequence + 1
	}
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	row := entity.ExecutionEvent{
		WorkspaceID: run.WorkspaceID, RunID: run.ID, Sequence: event.Sequence, Code: string(event.Code),
		At: event.At, Episode: event.Episode, HTTPStatus: event.HTTPStatus,
	}
	if err := db.Create(&row).Error; err != nil {
		return databaseError("记录测试事件", err)
	}
	return nil
}

// testEvents 读取已核对发起人和精确版本的同一测试日志。
func (r *ExecutionRepository) testEvents(ctx context.Context, run entity.ExecutionRun) ([]execution.TestEvent, error) {
	var rows []entity.ExecutionEvent
	if err := r.database.Session(ctx).Where("workspace_id = ? AND run_id = ?", run.WorkspaceID, run.ID).
		Order("sequence ASC").Find(&rows).Error; err != nil {
		return nil, databaseError("查询测试事件", err)
	}
	events := make([]execution.TestEvent, 0, len(rows))
	for _, row := range rows {
		events = append(events, execution.TestEvent{
			Sequence: row.Sequence, Code: execution.TestEventCode(row.Code), At: row.At,
			Episode: row.Episode, HTTPStatus: row.HTTPStatus,
		})
	}
	return events, nil
}
