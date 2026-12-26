// 本文件用行锁和租约隔离快速交付的领取、发布与冻结。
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

// Release 获取本人交付任务，普通目录没有自动任务。
func (r *DatasetRepository) Release(ctx context.Context, owner, id string) (*entity.Release, error) {
	var row entity.Release
	err := r.database.Session(ctx).
		Where("project=? AND dataset_id=?", owner, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

// ClaimRelease 仅重领已过期任务；旧执行器不能发布其结果。
func (r *DatasetRepository) ClaimRelease(ctx context.Context) (*entity.Release, error) {
	var job *entity.Release
	err := r.database.Transaction(ctx, func(ctx context.Context) error {
		tx := r.database.Session(ctx)
		var row entity.Release
		now := time.Now()
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("project = ? AND (status = ? OR (status = ? AND lease_until < ?))", domain.WorkspaceID, "QUEUED", "RUNNING", now).
			Order("created_at").
			Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		until := now.Add(16 * time.Minute)
		row.Lease = domain.ID("lease_")
		row.Until = &until
		row.Status = "RUNNING"
		row.Stage = "SOURCE"
		result := tx.Model(&row).
			Select("status", "stage", "lease", "lease_until").
			Updates(&row)
		if err := releaseChange(result); err != nil {
			return err
		}
		job = &row
		return nil
	})
	return job, err
}

// SaveRelease 更新阶段或一次性写入已验证结果，冻结记录不匹配运行态。
func (r *DatasetRepository) SaveRelease(ctx context.Context, row entity.Release) error {
	result := r.database.Session(ctx).Model(&row).
		Where("status=? AND lease=? AND lease_until>?", "RUNNING", row.Lease, time.Now()).
		Select("stage", "status", "digest", "artifact", "report", "candidate", "revision").
		Updates(&row)
	return releaseChange(result)
}

// DecideRelease 将当前批次决定和重排队原子提交，旧修订不复用。
func (r *DatasetRepository) DecideRelease(ctx context.Context, row entity.Release, expected string) error {
	result := r.database.Session(ctx).Model(&row).
		Where("status=? AND revision=?", expected, row.Revision).
		Select("status", "decisions").Updates(&row)
	return releaseChange(result)
}

// FreezeRelease 只确认用户看到的已校验摘要，重复或并发确认由条件更新裁决。
func (r *DatasetRepository) FreezeRelease(ctx context.Context, owner, id, digest string) error {
	now := time.Now().UTC()
	result := r.database.Session(ctx).Model(&entity.Release{}).
		Where("project=? AND dataset_id=? AND status=? AND digest=?", owner, id, "READY", digest).
		Updates(entity.Release{Status: "FROZEN", FrozenAt: &now})
	return releaseChange(result)
}

// releaseChange 拒绝丢失租约或已发生状态变更的写操作。
func releaseChange(result *gorm.DB) error {
	if result.Error != nil {
		return databaseError("更新交付任务", result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "release", "当前版本不可变更，请刷新确认处理状态")
	}
	return nil
}
