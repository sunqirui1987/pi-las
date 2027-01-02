// 本文件在运行结算事务中登记固定结果。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// InsertWorkflowResult 在共享事务中写入目录和固定索引；任一失败则均不生效。
func (r *DatasetRepository) InsertWorkflowResult(
	ctx context.Context,
	workspace string,
	item dataset.Dataset,
	index dataset.ResultIndex,
) error {
	if !r.database.InTransaction(ctx) {
		return errors.New("结果数据集必须在运行结算事务中登记")
	}
	if !storage.ValidKey(index.File.ObjectKey) || index.File.Size <= 0 || len(index.File.Digest) != 64 {
		return storage.NoReadRoute()
	}
	payload, err := json.Marshal(index.File)
	if err != nil {
		return err
	}
	if err := r.InsertDataset(ctx, workspace, item); err != nil {
		return err
	}
	row := entity.DatasetVersion{WorkspaceID: workspace, DatasetID: item.ID, Snapshot: payload}
	if err := r.database.Session(ctx).Create(&row).Error; err != nil {
		return databaseError("写入固定录制索引", err)
	}
	for id, location := range index.Sources {
		source := entity.DatasetVersionSource{
			WorkspaceID:  workspace,
			ResultID:     item.ID,
			SourceID:     id,
			ArtifactID:   artifactID(location),
			ConnectionID: location.ConnectionID,
			Bucket:       location.Bucket,
			Prefix:       location.Prefix,
		}
		if err := r.database.Session(ctx).Create(&source).Error; err != nil {
			return databaseError("登记结果录制来源", err)
		}
	}
	return nil
}

// CheckWorkflowBinding 锁定本工作台的输入登记直到提交，阻止并发换绑。
func (r *DatasetRepository) CheckWorkflowBinding(ctx context.Context, workspace string, input dataset.InputRevision) error {
	return r.lockInput(ctx, workspace, input, "SHARE")
}

// lockInput 先锁来源再锁登记。编辑直接取得排他锁，避免并发从共享锁升级。
func (r *DatasetRepository) lockInput(ctx context.Context, workspace string, input dataset.InputRevision, strength string) error {
	id, location := input.ID, input.Location
	if !r.database.InTransaction(ctx) {
		return errors.New("录制绑定校验需要业务事务")
	}
	locations := []storage.Location{location}
	if !location.Valid() {
		sources, err := r.resultSources(ctx, workspace, id)
		if err != nil {
			return err
		}
		locations = nil
		for _, source := range slices.Sorted(maps.Keys(sources)) {
			locations = append(locations, sources[source])
		}
	}
	for _, root := range locations {
		if source, ok := root.CaptureDataset(); ok {
			var recording entity.Dataset
			err := r.datasetDirectory(ctx, workspace).Clauses(clause.Locking{Strength: strength}).
				Where("id = ? AND source = ? AND format = ?", source, dataset.SourceCapture, entity.DatasetFormat).Take(&recording).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return storage.NoReadRoute()
			}
			if err != nil {
				return databaseError("复核采集登记", err)
			}
			continue
		}
		if err := lockRecordingRoot(readableKodoConnections(ctx, r.database.Session(ctx), workspace), root); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return storage.NoReadRoute()
			}
			return err
		}
	}
	var row entity.Dataset
	err := r.datasetDirectory(ctx, workspace).Clauses(clause.Locking{Strength: strength}).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return notFound("dataset_id")
	}
	if err != nil {
		return databaseError("复核输入目录绑定", err)
	}
	if datasetFromEntity(row).InputLocation() != location {
		return domain.Problem("INPUT_REVISION_CHANGED", "dataset_id", "输入数据集目录已换绑，请重新发起")
	}
	current, err := r.Dataset(ctx, workspace, id)
	if err != nil {
		return err
	}
	if current.Manifest.Digest != input.ResultRevision {
		return dataset.ReviewConflict()
	}
	return nil
}

// ReplaceResult 在持有登记排他锁时更新唯一当前引用，并为历史训练保留旧引用。
func (r *DatasetRepository) ReplaceResult(ctx context.Context, workspace string, input dataset.InputRevision, change dataset.ResultReplacement) error {
	if err := r.lockInput(ctx, workspace, input, "UPDATE"); err != nil {
		return err
	}
	payload, err := json.Marshal(change.Current)
	if err != nil {
		return err
	}
	tx := r.database.Session(ctx)
	var result *gorm.DB
	if input.ResultRevision == "" {
		row := entity.DatasetVersion{WorkspaceID: workspace, DatasetID: input.ID, Snapshot: payload}
		result = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	} else {
		result = tx.Model(&entity.DatasetVersion{}).Where("workspace_id = ? AND dataset_id = ?", workspace, input.ID).Update("snapshot", payload)
	}
	if result.Error != nil {
		return databaseError("切换当前标注清单", result.Error)
	}
	if result.RowsAffected != 1 {
		return dataset.ReviewConflict()
	}
	// 恢复到曾经保存的内容后再次编辑，复用同一摘要的历史记录。
	history := entity.DatasetLabelRevision{
		WorkspaceID: workspace,
		DatasetID:   input.ID,
		Labels:      change.Labels,
		File:        change.Previous,
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&history).Error; err != nil {
		return databaseError("登记历史标注引用", err)
	}
	return nil
}

// LabelRevision 仅在指定登记内按已发布的标注摘要查找，未被替换时由服务核对当前内容。
func (r *DatasetRepository) LabelRevision(ctx context.Context, workspace, id, labels string) (entity.CloudFile, bool, error) {
	var row entity.DatasetLabelRevision
	err := r.database.Session(ctx).Where("workspace_id = ? AND dataset_id = ? AND labels = ?", workspace, id, labels).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return entity.CloudFile{}, false, nil
	}
	if err != nil {
		return entity.CloudFile{}, false, databaseError("查询历史标注引用", err)
	}
	return row.File, true, nil
}

// resultIDs 查询当前工作台的固定结果登记，供目录标记和换绑检查使用。
func (r *DatasetRepository) resultIDs(ctx context.Context, workspace string) *gorm.DB {
	return r.database.Session(ctx).Model(&entity.DatasetVersion{}).Where("workspace_id = ?", workspace).Select("dataset_id")
}

// resultSources 只读取指定工作台结果的不可变目录，缺失时拒绝使用空目录。
func (r *DatasetRepository) resultSources(ctx context.Context, workspace, id string) (map[string]storage.Location, error) {
	var rows []entity.DatasetVersionSource
	err := r.database.Session(ctx).Where("workspace_id = ? AND dataset_id = ?", workspace, id).Find(&rows).Error
	if err != nil {
		return nil, databaseError("读取录制来源", err)
	}
	if len(rows) == 0 {
		return nil, storage.NoReadRoute()
	}
	sources := make(map[string]storage.Location, len(rows))
	for _, row := range rows {
		sources[row.SourceID] = storage.Location{
			Artifact:     artifactValue(row.ArtifactID),
			ConnectionID: row.ConnectionID,
			Bucket:       row.Bucket,
			Prefix:       row.Prefix,
		}
	}
	return sources, nil
}
