// 本文件只负责分区目录、领取租约和事务检查点，不访问云端。
package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	batch "github.com/sunqirui1987/pi-las/api/service/datasetbatch"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BatchRepository 与数据集和工作流共享事务，分区检查点不会落后于新提交的运行。
type BatchRepository struct {
	database *Database
}

// NewBatchRepository 使用现有网关连接。
func NewBatchRepository(database *Database) *BatchRepository {
	return &BatchRepository{database: database}
}

// Create 原子保存批次和零号扫描分区。
func (r *BatchRepository) Create(ctx context.Context, row entity.DatasetBatch) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		if err := db.Create(&row).Error; err != nil {
			return databaseError("登记批次", err)
		}
		now := time.Now().UTC()
		first := entity.DatasetPartition{
			WorkspaceID: row.WorkspaceID,
			BatchID:     row.ID,
			Prefix:      row.Prefix,
			NextAt:      &now,
			Phase:       batch.Scan,
		}
		if err := db.Create(&first).Error; err != nil {
			return databaseError("登记扫描起点", err)
		}
		return nil
	})
}

// batchProgress 在同一查询快照中读取汇总列和零号检查点的错误。
type batchProgress struct {
	// DatasetBatch 保存已发现的录制统计。
	entity.DatasetBatch `gorm:"embedded"`
	ScanFailure         string
}

// progress 按复合主键读取扫描状态，不扫描全部分区，不重复存储错误。
func (r *BatchRepository) progress(ctx context.Context, actor auth.Identity) *gorm.DB {
	table := (entity.DatasetBatch{}).TableName()
	scan := r.database.Session(ctx).Model(&entity.DatasetPartition{}).Select("failure").
		Where("workspace_id = ? AND batch_id = "+table+".id AND position = 0", actor.WorkspaceID)
	return r.owned(ctx, actor).Select(table+".*, (?) AS scan_failure", scan)
}

// batchSummary 从独立累计列投影，扫描失败不计为录制失败。
func batchSummary(row batchProgress) batch.Summary {
	return batch.Summary{
		ID:          row.ID,
		Name:        row.Name,
		Scanned:     row.Scanned,
		ScanFailure: row.ScanFailure,
		Total:       row.Total,
		Completed:   row.Completed,
		Failed:      row.Failed,
		Bytes:       row.Bytes,
		Episodes:    row.Episodes,
	}
}

// owned 限制到当前工作台与真实发起人。
func (r *BatchRepository) owned(ctx context.Context, actor auth.Identity) *gorm.DB {
	return r.database.Session(ctx).Model(&entity.DatasetBatch{}).Where("workspace_id = ? AND subject = ?", actor.WorkspaceID, actor.Subject)
}

// List 仅返回最近五十个本人批次。
func (r *BatchRepository) List(ctx context.Context, actor auth.Identity) ([]batch.Summary, error) {
	var rows []batchProgress
	if err := r.progress(ctx, actor).Order("created_at DESC,id DESC").Limit(50).Find(&rows).Error; err != nil {
		return nil, databaseError("列举批次", err)
	}
	items := make([]batch.Summary, 0, len(rows))
	for _, row := range rows {
		items = append(items, batchSummary(row))
	}
	return items, nil
}

// Page 每次最多返回五十个录制分区，扫描状态独立于分页。
func (r *BatchRepository) Page(ctx context.Context, actor auth.Identity, id string, after int64, failedOnly bool) (batch.Page, error) {
	var row batchProgress
	err := r.progress(ctx, actor).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return batch.Page{}, notFound("batch_id")
	}
	if err != nil {
		return batch.Page{}, databaseError("查询批次", err)
	}
	var parts []entity.DatasetPartition
	query := r.database.Session(ctx).Where("workspace_id = ? AND batch_id = ?", actor.WorkspaceID, id)
	if failedOnly {
		query = query.Where("failure <> ''")
	}
	query = query.Where("position > ?", after)
	err = query.Order("position").Limit(51).Find(&parts).Error
	if err != nil {
		return batch.Page{}, databaseError("读取批次分区", err)
	}
	page := batch.Page{Summary: batchSummary(row), Items: make([]batch.Partition, 0, len(parts))}
	if len(parts) > 50 {
		page.Next = parts[49].Position
		parts = parts[:50]
	}
	for _, part := range parts {
		page.Items = append(page.Items, batch.Partition{
			Folder:    strings.TrimPrefix(part.Prefix, row.Prefix),
			Position:  part.Position,
			Phase:     part.Phase,
			Failure:   part.Failure,
			DatasetID: part.DatasetID,
			Revision:  part.Revision,
			RunID:     part.RunID,
			ResultID:  part.ResultID,
			Bytes:     part.Bytes,
			Episodes:  part.Episodes,
		})
	}
	return page, nil
}

// partitionConflict 拒绝重复结算和过期执行者。
func partitionConflict() error {
	return domain.Problem("CONFLICT", "partition", "分区状态已变化，请重新读取")
}

// partScope 统一限定资源和租约，领取者不能提交其他批次的分区。
func partScope(db *gorm.DB, p entity.DatasetPartition) *gorm.DB {
	return db.Model(&entity.DatasetPartition{}).
		Where("workspace_id = ? AND batch_id = ? AND position = ? AND lease = ?", p.WorkspaceID, p.BatchID, p.Position, p.Lease)
}

// Claim 以到期时间同时表示轮询时刻和租约截止，终态没有到期时间。
func (r *BatchRepository) Claim(ctx context.Context) (*batch.Job, error) {
	var job *batch.Job
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		var part entity.DatasetPartition
		now := time.Now().UTC()
		err := db.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("workspace_id = ? AND next_at <= ?", domain.WorkspaceID, now).
			Order("next_at,batch_id,position").Take(&part).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return databaseError("领取数据集分区", err)
		}
		var row entity.DatasetBatch
		if err := db.Where("workspace_id = ? AND id = ?", part.WorkspaceID, part.BatchID).Take(&row).Error; err != nil {
			return databaseError("读取分区计划", err)
		}
		lease := domain.ID("lease_")
		result := partScope(db, part).Updates(map[string]any{
			"lease":   lease,
			"next_at": now.Add(batch.LeaseDuration),
		})
		if result.Error != nil {
			return databaseError("保存分区租约", result.Error)
		}
		if result.RowsAffected != 1 {
			return partitionConflict()
		}
		part.Lease = lease
		job = &batch.Job{Batch: row, Part: part}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return job, nil
}

// Commit 先锁定领取记录，再创建业务记录，最后复核租约并提交增量统计。
func (r *BatchRepository) Commit(ctx context.Context, job *batch.Job, work batch.CommitWork) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		part := &job.Part
		var old entity.DatasetPartition
		err := partScope(db, *part).Clauses(clause.Locking{Strength: "UPDATE"}).Where("next_at > ?", time.Now().UTC()).Take(&old).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return partitionConflict()
		}
		if err != nil {
			return databaseError("锁定分区检查点", err)
		}
		if work != nil {
			if err := work(tx); err != nil {
				return err
			}
		}
		now := time.Now().UTC()
		var next *time.Time
		changes := map[string]any{}
		if part.Failure != "" {
			if part.Position > 0 {
				changes["failed"] = gorm.Expr("failed + 1")
			}
		} else if part.Phase == batch.Done {
			if part.Position == 0 {
				changes["scanned"] = true
			} else {
				changes["completed"] = gorm.Expr("completed + 1")
			}
		} else {
			due := now.Add(job.Delay)
			next = &due
		}
		if part.Bytes != old.Bytes {
			changes["bytes"] = gorm.Expr("bytes + ?", part.Bytes-old.Bytes)
		}
		if part.Episodes != old.Episodes {
			changes["episodes"] = gorm.Expr("episodes + ?", part.Episodes-old.Episodes)
		}
		if len(job.Children) > 0 {
			if old.Phase != batch.Scan {
				return partitionConflict()
			}
			children := make([]entity.DatasetPartition, 0, len(job.Children))
			for i, prefix := range job.Children {
				children = append(children, entity.DatasetPartition{
					WorkspaceID: part.WorkspaceID,
					BatchID:     part.BatchID,
					Position:    job.Batch.Total + int64(i) + 1,
					Prefix:      prefix,
					Phase:       batch.Import,
					NextAt:      &now,
				})
			}
			// 跨页重复的目录意味着清单不稳定，回滚整页，不能跳过或重复执行。
			inserted := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&children)
			if inserted.Error != nil {
				return databaseError("持久化目录页", inserted.Error)
			}
			if inserted.RowsAffected != int64(len(children)) {
				return domain.Problem("INPUT_REVISION_CHANGED", "marker", "分页包含重复目录，请核对来源")
			}
			changes["total"] = gorm.Expr("total + ?", len(children))
		}
		if len(changes) > 0 {
			result := db.Model(&entity.DatasetBatch{}).Where("workspace_id = ? AND id = ? AND subject = ?", part.WorkspaceID, part.BatchID, job.Batch.Subject).Updates(changes)
			if result.Error != nil {
				return databaseError("更新分区统计", result.Error)
			}
			if result.RowsAffected != 1 {
				return partitionConflict()
			}
		}
		result := partScope(db, *part).Where("next_at > ?", time.Now().UTC()).Updates(map[string]any{
			"phase":      part.Phase,
			"marker":     part.Marker,
			"dataset_id": part.DatasetID,
			"revision":   part.Revision,
			"run_id":     part.RunID,
			"result_id":  part.ResultID,
			"bytes":      part.Bytes,
			"episodes":   part.Episodes,
			"failure":    part.Failure,
			"lease":      "",
			"next_at":    next,
		})
		if result.Error != nil {
			return databaseError("提交分区进度", result.Error)
		}
		if result.RowsAffected != 1 {
			return partitionConflict()
		}
		return nil
	})
}

// Retry 只移动本人失败检查点，已终止的工作流不得因重试重新派发。
func (r *BatchRepository) Retry(ctx context.Context, actor auth.Identity, id string, position int64) (entity.DatasetPartition, error) {
	var part entity.DatasetPartition
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("workspace_id = ? AND batch_id = ? AND position = ? AND batch_id IN (?)", actor.WorkspaceID, id, position, r.owned(tx, actor).Select("id")).Take(&part).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return partitionConflict()
		}
		if err != nil {
			return databaseError("锁定失败分区", err)
		}
		result := db.Model(&entity.DatasetPartition{}).
			Where("workspace_id = ? AND batch_id = ? AND position = ? AND batch_id IN (?)", actor.WorkspaceID, id, position, r.owned(tx, actor).Select("id")).
			Where("failure <> '' AND failure <> 'WORKFLOW_FAILED' AND next_at IS NULL").
			Updates(map[string]any{"failure": "", "next_at": time.Now().UTC()})
		if result.Error != nil {
			return databaseError("恢复失败分区", result.Error)
		}
		if result.RowsAffected != 1 {
			return partitionConflict()
		}
		if position == 0 {
			return nil
		}
		result = r.owned(tx, actor).Where("id = ? AND failed > 0", id).Update("failed", gorm.Expr("failed - 1"))
		if result.Error != nil {
			return databaseError("更新分区失败计数", result.Error)
		}
		if result.RowsAffected != 1 {
			return partitionConflict()
		}
		return nil
	})
	return part, err
}
