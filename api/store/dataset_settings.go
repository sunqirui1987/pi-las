// 本文件按共享范围维护登记，并依靠数据库保护已有数据集引用。
package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"gorm.io/gorm"
)

// UpdateDatasetMetadata 只更新名称列，不影响同时进行的绑定或结果发布。
func (r *DatasetRepository) UpdateDatasetMetadata(ctx context.Context, projectID, datasetID string, input dataset.Metadata) error {
	result := r.datasetDirectory(ctx, projectID).Model(&entity.Dataset{}).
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
func (r *DatasetRepository) UpdateRecording(ctx context.Context, projectID, datasetID string, input dataset.RecordingEdit) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		query := readableKodoConnections(tx, r.database.Session(tx), projectID)
		if err := lockRecordingRoot(query, input.Location); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return kodo.NoReadRoute()
			}
			return err
		}
		// 历史交付没有独立位置，恢复与下载仍从这条登记解析路径。
		delivery := r.database.Session(tx).Model(&entity.Release{}).
			Select("1").Where("project = ? AND dataset_id = ?", projectID, datasetID)
		result := r.datasetDirectory(tx, projectID).Model(&entity.Dataset{}).
			Where("id = ? AND source = ? AND format = ? AND published_snapshot_id = ''", datasetID, dataset.SourceKodo, dataset.LeRobotV3).
			Where("connection_id = ? AND bucket = ? AND prefix = ?", input.Previous.ConnectionID, input.Previous.Bucket, input.Previous.Prefix).
			Where("NOT EXISTS (?)", delivery).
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
			release, err := r.Release(tx, projectID, datasetID)
			if err != nil {
				return databaseError("检查录制交付引用", err)
			}
			if release != nil {
				return domain.Problem("CONFLICT", "directory", "此录制已有交付记录，不能更换目录")
			}
			return dataset.DirectoryEditConflict()
		}
		return nil
	})
}

// DeleteDataset 由范围复合外键裁决并发删除和新建引用，避免先检查再删除的竞态。
func (r *DatasetRepository) DeleteDataset(ctx context.Context, projectID, datasetID string) error {
	result := r.datasetDirectory(ctx, projectID).Where("id = ?", datasetID).Delete(&entity.Dataset{})
	if result.Error != nil {
		var constraint *pgconn.PgError
		if errors.As(result.Error, &constraint) && constraint.Code == "23503" {
			return domain.Problem("CONFLICT", "dataset_id", "此数据集已有快照、运行或交付记录，无法删除")
		}
		return databaseError("删除数据集", result.Error)
	}
	if result.RowsAffected != 1 {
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
