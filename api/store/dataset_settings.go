// 本文件按共享范围维护登记，和录制目录绑定。
package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
	"gorm.io/gorm"
)

// UpdateDatasetMetadata 只更新名称列，不影响同时进行的绑定。
func (r *DatasetRepository) UpdateDatasetMetadata(ctx context.Context, workspaceID, datasetID string, input dataset.Metadata) error {
	result := r.datasetDirectory(ctx, workspaceID).Model(&entity.Dataset{}).
		Where("id = ?", datasetID).
		Select("name", "display_name").Updates(entity.Dataset{Name: input.Name, DisplayName: input.DisplayName})
	if result.Error != nil {
		return datasetNameError("更新数据集名称", result.Error)
	}
	if result.RowsAffected != 1 {
		return notFound("dataset_id")
	}
	return nil
}

// UpdateRecording 锁定新源授权，再按原位置原子更新名称、目录和 Episode 数。
func (r *DatasetRepository) UpdateRecording(ctx context.Context, workspaceID, datasetID string, input dataset.RecordingEdit) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		query := readableKodoConnections(tx, r.database.Session(tx), workspaceID)
		if err := lockRecordingRoot(query, input.Location); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return storage.NoReadRoute()
			}
			return err
		}
		result := r.datasetDirectory(tx, workspaceID).Model(&entity.Dataset{}).
			Where("id NOT IN (?)", r.resultIDs(tx, workspaceID)).
			Where("id = ? AND source = ?", datasetID, dataset.SourceKodo).
			Where("connection_id = ? AND bucket = ? AND prefix = ?", input.Previous.ConnectionID, input.Previous.Bucket, input.Previous.Prefix).
			Updates(map[string]any{
				"name":          input.Metadata.Name,
				"display_name":  input.Metadata.DisplayName,
				"connection_id": input.Location.ConnectionID,
				"bucket":        input.Location.Bucket,
				"prefix":        input.Location.Prefix,
				"episodes":      input.Episodes,
			})
		if result.Error != nil {
			return datasetNameError("更新录制登记", result.Error)
		}
		if result.RowsAffected != 1 {
			return dataset.DirectoryEditConflict()
		}
		return nil
	})
}

// DeleteDataset 按工作空间删除指定登记，不改动远端录制。
func (r *DatasetRepository) DeleteDataset(ctx context.Context, workspaceID, datasetID string) error {
	result := r.datasetDirectory(ctx, workspaceID).Where("id = ? AND id NOT IN (?)", datasetID, r.resultIDs(ctx, workspaceID)).Delete(&entity.Dataset{})
	if result.Error != nil {
		return databaseError("删除数据集", result.Error)
	}
	if result.RowsAffected != 1 {
		if item, err := r.Dataset(ctx, workspaceID, datasetID); err == nil && item.IsResult {
			return domain.Problem("CONFLICT", "dataset_id", "工作流结果保留为固定数据集")
		} else if err != nil {
			return err
		}
		return notFound("dataset_id")
	}
	return nil
}

// datasetNameError 统一处理登记和编辑时数据库裁决的名称冲突。
func datasetNameError(operation string, err error) error {
	var constraint *pgconn.PgError
	if errors.As(err, &constraint) && constraint.Code == "23505" && constraint.ConstraintName == entity.DatasetNameIndex {
		return domain.Problem("CONFLICT", "name", "工作台已有同名数据集，请使用其他名称")
	}
	return databaseError(operation, err)
}
