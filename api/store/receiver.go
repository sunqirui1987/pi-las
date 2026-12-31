// 本文件保存进程领取与存活检查点。启动后失联的订阅禁止重新派发。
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

const receiverLease = 20 * time.Second

// ClaimReceiver 在短事务中领取最早的计划，只有提交成功后才允许启动进程。
func (r *CaptureRepository) ClaimReceiver(ctx context.Context) (entity.Capture, error) {
	var row entity.Capture
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		enabled := db.Model(&entity.User{}).Select("id").Where("disabled = ?", false)
		err := db.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("workspace_id = ? AND plan IS NOT NULL AND state = ? AND owner IN (?)", domain.WorkspaceID, "STARTING", enabled).
			Where("expires_at > ?", time.Now()).Order("created_at").Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return databaseError("领取 ROS 订阅", err)
		}
		until := time.Now().Add(receiverLease)
		row.LeaseUntil = &until
		row.State = "LAUNCHING"
		result := db.Model(&row).Where("workspace_id = ? AND id = ? AND state = ?", row.WorkspaceID, row.ID, "STARTING").
			Select("state", "lease_until").Updates(row)
		if result.Error != nil {
			return databaseError("写入订阅启动检查点", result.Error)
		}
		if result.RowsAffected != 1 {
			return notFound("id")
		}
		return nil
	})
	return row, err
}

// RefreshReceiver 复核成员和进程租约，在同一条更新中取回停止请求。
func (r *CaptureRepository) RefreshReceiver(ctx context.Context, row entity.Capture) (string, error) {
	db := r.database.Session(ctx)
	enabled := db.Model(&entity.User{}).Select("id").Where("disabled = ?", false)
	var current entity.Capture
	now := time.Now()
	result := db.Model(&current).Clauses(clause.Returning{Columns: []clause.Column{{Name: "state"}}}).
		Where("workspace_id = ? AND id = ? AND owner = ? AND owner IN (?)", row.WorkspaceID, row.ID, row.Owner, enabled).
		Where("plan IS NOT NULL AND lease_until > ? AND expires_at > ? AND state IN ?", now, now, []string{"LAUNCHING", "RECEIVING", "STOPPING", "SEALED"}).
		Update("lease_until", now.Add(receiverLease))
	if result.Error != nil {
		return "", databaseError("更新订阅租约", result.Error)
	}
	if result.RowsAffected != 1 {
		return "", notFound("id")
	}
	return current.State, nil
}

// FailReceiver 仅结算尚未封存的进程，删除或刚完成的录制不再改写。
func (r *CaptureRepository) FailReceiver(ctx context.Context, row entity.Capture, reason string) (bool, error) {
	result := r.database.Session(ctx).Model(&entity.Capture{}).
		Where("workspace_id = ? AND id = ? AND owner = ? AND plan IS NOT NULL", row.WorkspaceID, row.ID, row.Owner).
		Where("state IN ?", []string{"LAUNCHING", "RECEIVING", "STOPPING"}).
		Updates(entity.Capture{State: "FAILED", Failure: reason})
	if result.Error != nil {
		return false, databaseError("结算订阅失败", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// ReapReceivers 对崩溃后没有续租的录制记录中断，保留记录供成员检查。
func (r *CaptureRepository) ReapReceivers(ctx context.Context) ([]entity.Capture, error) {
	var rows []entity.Capture
	result := r.database.Session(ctx).Model(&rows).Clauses(clause.Returning{Columns: []clause.Column{{Name: "id"}}}).
		Where("workspace_id = ? AND plan IS NOT NULL AND state IN ?", domain.WorkspaceID, []string{"LAUNCHING", "RECEIVING", "STOPPING"}).
		Where("lease_until <= ?", time.Now()).Updates(entity.Capture{State: "FAILED", Failure: "INTERRUPTED"})
	if result.Error != nil {
		return nil, databaseError("回收过期订阅", result.Error)
	}
	return rows, nil
}
