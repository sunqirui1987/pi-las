// 本文件在运行完成事务中固定目标并原子发布已验证的数据集结果。
package store

import (
	"context"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PinTarget 返回数据库中的精确 TARGET 根，发布时持有共享锁至事务结束。
func (r *DatasetRepository) PinTarget(ctx context.Context, workspaceID, datasetID string, lock bool) (dataset.TargetPin, error) {
	var row entity.Dataset
	query := r.database.Session(ctx).Where("workspace_id = ? AND id = ? AND source = ?", workspaceID, datasetID, dataset.SourceTarget)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return dataset.TargetPin{}, notFound("target_dataset_id")
	}
	if err != nil {
		return dataset.TargetPin{}, databaseError("固定运行结果目标", err)
	}
	item := datasetFromEntity(row)
	var connection entity.KodoConnection
	connectionQuery := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Where("workspace_id = ? AND id = ? AND bucket = ? AND disabled = ? AND result_only = ?", workspaceID, item.Location.ConnectionID, item.Location.Bucket, false, true)
	if lock {
		connectionQuery = connectionQuery.Clauses(clause.Locking{Strength: "SHARE"})
	}
	err = connectionQuery.Take(&connection).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return dataset.TargetPin{}, domain.Problem("NO_ALLOWED_ROUTE", "target_dataset_id", "结果目标未启用或授权已变化")
	}
	if err != nil {
		return dataset.TargetPin{}, databaseError("复核运行结果目标", err)
	}
	if !strings.HasPrefix(item.Location.Prefix, connection.Prefix) {
		return dataset.TargetPin{}, domain.Problem("NO_ALLOWED_ROUTE", "target_dataset_id", "结果目标未启用或授权已变化")
	}
	return dataset.TargetPin{DatasetID: item.ID, Format: item.Format, Location: item.Location}, nil
}

// PublishRunOutput 在调用方的运行完成事务中登记已验证的位置和快照。
func (r *DatasetRepository) PublishRunOutput(ctx context.Context, workspaceID string, item dataset.Dataset, snapshot dataset.Snapshot) error {
	if snapshot.DatasetID != item.ID || !snapshot.Location.Valid() || snapshot.Location != item.Location {
		return domain.Problem("INVALID_INPUT", "output", "待发布运行结果不完整")
	}
	item.PublishedSnapshotID = snapshot.ID
	if err := r.InsertDataset(ctx, workspaceID, item); err != nil {
		return err
	}
	return r.InsertSnapshot(ctx, workspaceID, snapshot)
}
