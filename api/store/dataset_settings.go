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
	"gorm.io/gorm/clause"
)

// UpdateDatasetMetadata 只更新名称列，不影响同时进行的绑定。
func (r *DatasetRepository) UpdateDatasetMetadata(ctx context.Context, workspaceID, datasetID string, input dataset.Metadata) error {
	query := r.datasetDirectory(ctx, workspaceID).Model(&entity.Dataset{}).Where("id = ?", datasetID)
	updates := map[string]any{"name": input.Name, "display_name": input.DisplayName}
	if input.Origin != nil {
		query = query.Where("source = ? AND id NOT IN (?)", dataset.SourceKodo, r.resultIDs(ctx, workspaceID))
		updates["device"] = input.Origin.Device
		updates["recorded_at"] = input.Origin.RecordedAt
	}
	result := query.Updates(updates)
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
		if err := r.queueConversion(tx, workspaceID, input.Location, input.Format); err != nil {
			return err
		}
		var previous entity.Dataset
		err := r.datasetDirectory(tx, workspaceID).Select("artifact_id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", datasetID).Take(&previous).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return dataset.DirectoryEditConflict()
		}
		if err != nil {
			return databaseError("读取原录制引用", err)
		}
		origin := input.Metadata.Origin
		if origin == nil {
			origin = &dataset.Provenance{}
		}
		result := r.datasetDirectory(tx, workspaceID).Model(&entity.Dataset{}).
			Where("id NOT IN (?)", r.resultIDs(tx, workspaceID)).
			Where("id = ? AND source = ?", datasetID, dataset.SourceKodo).
			Where("connection_id = ? AND bucket = ? AND prefix = ?", input.Previous.ConnectionID, input.Previous.Bucket, input.Previous.Prefix).
			Updates(map[string]any{
				"name":          input.Metadata.Name,
				"device":        origin.Device,
				"recorded_at":   origin.RecordedAt,
				"display_name":  input.Metadata.DisplayName,
				"connection_id": input.Location.ConnectionID,
				"bucket":        input.Location.Bucket,
				"prefix":        input.Location.Prefix,
				"episodes":      episodeCount(input.Episodes),
				"duration_ns":   input.DurationNS,
				"format":        entity.DatasetFormat,
				"artifact_id":   artifactID(input.Location),
			})
		if result.Error != nil {
			return datasetNameError("更新录制登记", result.Error)
		}
		if result.RowsAffected != 1 {
			return dataset.DirectoryEditConflict()
		}
		return r.releaseArtifacts(tx, workspaceID, previous, nil)
	})
}

// DeleteDataset 删除共享登记，数据库同时删除其固定结果索引。
func (r *DatasetRepository) DeleteDataset(ctx context.Context, workspaceID, datasetID string) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		// 与工作流结算的共享锁互斥，避免留下失去媒体授权的结果。
		var row entity.Dataset
		err := r.datasetDirectory(tx, workspaceID).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", datasetID).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return notFound("dataset_id")
		}
		if err != nil {
			return databaseError("锁定数据集登记", err)
		}
		if row.Source == string(dataset.SourceCapture) {
			location := storage.CaptureLocation(datasetID)
			for _, model := range []any{&entity.Dataset{}, &entity.DatasetVersionSource{}} {
				var count int64
				err := r.database.Session(tx).Model(model).Where("workspace_id = ? AND connection_id = ? AND bucket = ? AND prefix = ?", workspaceID, location.ConnectionID, location.Bucket, location.Prefix).Count(&count).Error
				if err != nil {
					return databaseError("复核工作流结果引用", err)
				}
				if count > 0 {
					return domain.Problem("CONFLICT", "dataset_id", "该采集仍被工作流结果引用，请先删除相关结果")
				}
			}
		}
		var artifacts []string
		if row.Source == string(dataset.SourceKodo) && row.ConnectionID == "" {
			err := r.database.Session(tx).Model(&entity.DatasetVersionSource{}).
				Where("workspace_id = ? AND dataset_id = ? AND artifact_id IS NOT NULL", workspaceID, datasetID).
				Pluck("artifact_id", &artifacts).Error
			if err != nil {
				return databaseError("读取结果文件引用", err)
			}
		}
		result := r.datasetDirectory(tx, workspaceID).Where("id = ?", datasetID).Delete(&entity.Dataset{})
		if result.Error != nil {
			return databaseError("删除数据集", result.Error)
		}
		if result.RowsAffected != 1 {
			return notFound("dataset_id")
		}
		return r.releaseArtifacts(tx, workspaceID, row, artifacts)
	})
}

// datasetNameError 统一处理登记和编辑时数据库裁决的名称冲突。
func datasetNameError(operation string, err error) error {
	var constraint *pgconn.PgError
	if errors.As(err, &constraint) && constraint.Code == "23505" && constraint.ConstraintName == "pilas_recording_link" {
		return domain.Problem("CONFLICT", "recording_id", "该采集记录已登记")
	}
	if errors.As(err, &constraint) && constraint.Code == "23505" && constraint.ConstraintName == entity.DatasetNameIndex {
		return domain.Problem("CONFLICT", "name", "工作台已有同名数据集，请使用其他名称")
	}
	return databaseError(operation, err)
}
