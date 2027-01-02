// 本文件管理登记和结果清单的工作台范围查询，多来源结果按登记载入各原始目录。
package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
	"gorm.io/gorm"
)

// DatasetRepository 将工作台内的登记与不可变快照保存到独立表中。
type DatasetRepository struct {
	database *Database
}

var _ dataset.Repository = (*DatasetRepository)(nil)

// NewDatasetRepository 注入回执和各业务仓储共用的数据库事务边界。
func NewDatasetRepository(database *Database) *DatasetRepository {
	return &DatasetRepository{database: database}
}

// InsertDataset 在当前事务登记目录；工作台重名由数据库唯一索引裁决。
func (r *DatasetRepository) InsertDataset(ctx context.Context, workspaceID string, item dataset.Dataset) error {
	if err := r.queueConversion(ctx, workspaceID, item.Location, item.Format); err != nil {
		return err
	}
	if item.Source != dataset.SourceUnbound {
		item.Format = entity.DatasetFormat
	}
	row := entity.Dataset{
		ArtifactID:   artifactID(item.Location),
		WorkspaceID:  workspaceID,
		Source:       string(item.Source),
		Episodes:     item.Episodes,
		ID:           item.ID,
		Name:         item.Name,
		DisplayName:  item.DisplayName,
		Format:       item.Format,
		RecordingID:  item.RecordingID,
		RecordedAt:   item.RecordedAt,
		DurationNS:   item.DurationNS,
		ConnectionID: item.Location.ConnectionID,
		Bucket:       item.Location.Bucket,
		Prefix:       item.Location.Prefix,
	}
	if item.Device != "" {
		row.Device = &item.Device
	}
	if err := r.database.Session(ctx).Create(&row).Error; err != nil {
		return datasetNameError("登记数据集", err)
	}
	return nil
}

// BindDataset 只替换未绑定记录的来源；并发请求最多一个提交成功。
func (r *DatasetRepository) BindDataset(ctx context.Context, workspaceID, datasetID string, location storage.Location, episodes int, format string, origin dataset.Provenance, duration *int64) error {
	if err := r.queueConversion(ctx, workspaceID, location, format); err != nil {
		return err
	}
	result := r.database.Session(ctx).Model(&entity.Dataset{}).
		Where("workspace_id = ? AND id = ? AND source = ?", workspaceID, datasetID, dataset.SourceUnbound).
		Updates(map[string]any{
			"source":        string(dataset.SourceKodo),
			"episodes":      episodeCount(episodes),
			"device":        origin.Device,
			"recorded_at":   origin.RecordedAt,
			"duration_ns":   duration,
			"format":        entity.DatasetFormat,
			"artifact_id":   artifactID(location),
			"connection_id": location.ConnectionID,
			"bucket":        location.Bucket,
			"prefix":        location.Prefix,
		})
	if result.Error != nil {
		return databaseError("绑定数据集目录", result.Error)
	}
	if result.RowsAffected != 1 {
		return dataset.BindingConflict()
	}
	return nil
}

// datasetDetail 将登记和固定结果索引放在同一查询快照内。
type datasetDetail struct {
	entity.Dataset `gorm:"embedded"`
	ResultSnapshot []byte
}

// Dataset 按工作空间同时查找登记和结果索引，避免并发删除时将结果误识别为源录制。
func (r *DatasetRepository) Dataset(ctx context.Context, workspaceID, datasetID string) (dataset.Dataset, error) {
	var row datasetDetail
	snapshot := r.database.Session(ctx).Model(&entity.DatasetVersion{}).Select("snapshot").
		Where("workspace_id = ? AND dataset_id = ?", workspaceID, datasetID)
	table := (entity.Dataset{}).TableName()
	err := r.datasetDirectory(ctx, workspaceID).Model(&entity.Dataset{}).
		Select(table+".*, (?) AS result_snapshot", snapshot).Where("id = ?", datasetID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return dataset.Dataset{}, notFound("dataset_id")
	}
	if err != nil {
		return dataset.Dataset{}, databaseError("读取数据集", err)
	}
	item := datasetFromEntity(row.Dataset)
	if len(row.ResultSnapshot) != 0 {
		result := dataset.ResultSnapshot{Location: item.InputLocation()}
		if err := json.Unmarshal(row.ResultSnapshot, &item.Manifest); err != nil || !storage.ValidKey(item.Manifest.ObjectKey) {
			return dataset.Dataset{}, notFound("dataset_id")
		}
		if !result.Location.Valid() {
			result.Sources, err = r.resultSources(ctx, workspaceID, datasetID)
			if err != nil {
				return dataset.Dataset{}, err
			}
		}
		item.Result = &result
		item.IsResult = true
	}
	if item.Location.Artifact != "" && !item.IsResult {
		if err := r.loadConversions(ctx, workspaceID, []*dataset.Dataset{&item}); err != nil {
			return dataset.Dataset{}, err
		}
	}
	return item, nil
}

// datasetSummary 标记是否为结果数据集，列表无需读取固定索引正文。
type datasetSummary struct {
	entity.Dataset `gorm:"embedded"`
	IsResult       bool
}

// catalogScope 统一待转换提示与目录页的名称、游标及工作台范围。
func (r *DatasetRepository) catalogScope(ctx context.Context, workspaceID string, query dataset.CatalogScope) *gorm.DB {
	statement := r.datasetDirectory(ctx, workspaceID).Model(&entity.Dataset{})
	if query.BeforeRecording != nil {
		statement = statement.Where("(recorded_at < ? OR (recorded_at = ? AND lower(name) > lower(?)) OR recorded_at IS NULL)",
			*query.BeforeRecording, *query.BeforeRecording, query.AfterName)
	} else if query.AfterName != "" {
		statement = statement.Where("recorded_at IS NULL AND lower(name) > lower(?)", query.AfterName)
	}
	if query.Search != "" {
		statement = statement.Where("(strpos(lower(name), lower(?)) > 0 OR strpos(lower(display_name), lower(?)) > 0)", query.Search, query.Search)
	}
	return statement
}

// HasPendingConversions 从队列索引定位仍被当前目录引用的转换，最多取一条。
func (r *DatasetRepository) HasPendingConversions(ctx context.Context, workspaceID string, query dataset.CatalogScope) (bool, error) {
	table := (entity.ConversionTask{}).TableName()
	items := r.catalogScope(ctx, workspaceID, query).Select("1").Where("artifact_id = " + table + ".revision")
	var hit []int
	err := r.database.Session(ctx).Model(&entity.ConversionTask{}).Select("1").
		Where("workspace_id = ? AND state IN ?", workspaceID, []string{dataset.Queued, dataset.Running}).
		Where("EXISTS (?)", items).Limit(1).Find(&hit).Error
	if err != nil {
		return false, databaseError("检查就绪目录中的待转换登记", err)
	}
	return len(hit) != 0, nil
}

// Datasets 按名称筛选当前工作台，在同一快照读取登记和结果标记。
func (r *DatasetRepository) Datasets(ctx context.Context, workspaceID string, query dataset.CatalogScope) ([]dataset.Dataset, error) {
	table := (entity.Dataset{}).TableName()
	result := r.resultIDs(ctx, workspaceID).Where("dataset_id = " + table + ".id")
	statement := r.catalogScope(ctx, workspaceID, query).
		Select(table+".*, EXISTS (?) AS is_result", result)
	switch query.Kind {
	case "result":
		statement = statement.Where("EXISTS (?)", result)
	case "unbound":
		statement = statement.Where("source = ?", dataset.SourceUnbound)
	case "recording":
		statement = statement.Where("source <> ? AND NOT EXISTS (?)", dataset.SourceUnbound, result)
	case "ready":
		ready := r.database.Session(ctx).Model(&entity.ConversionTask{}).Select("revision").Where("workspace_id = ? AND state = ?", workspaceID, dataset.Ready)
		statement = statement.Where("source <> ? AND (artifact_id IS NULL OR artifact_id IN (?))", dataset.SourceUnbound, ready)
	}
	var rows []datasetSummary
	if err := statement.Order("recorded_at DESC NULLS LAST, lower(name) ASC").Limit(dataset.CatalogSize + 1).Find(&rows).Error; err != nil {
		return nil, databaseError("列出数据集", err)
	}
	items := make([]dataset.Dataset, 0, len(rows))
	for _, row := range rows {
		item := datasetFromEntity(row.Dataset)
		item.IsResult = row.IsResult
		items = append(items, item)
	}
	var converted []*dataset.Dataset
	for i := range items {
		if items[i].Location.Artifact != "" && !items[i].IsResult {
			converted = append(converted, &items[i])
		}
	}
	if err := r.loadConversions(ctx, workspaceID, converted); err != nil {
		return nil, err
	}
	return items, nil
}

// datasetDirectory 按工作空间约束共享数据集查询。
func (r *DatasetRepository) datasetDirectory(ctx context.Context, workspaceID string) *gorm.DB {
	return r.database.Session(ctx).
		Where("workspace_id = ?", workspaceID)
}

// datasetFromEntity 只投影可供业务使用的目录引用，不返回数据库行。
func datasetFromEntity(row entity.Dataset) dataset.Dataset {
	origin := dataset.Provenance{RecordedAt: row.RecordedAt}
	if row.Device != nil {
		origin.Device = *row.Device
	}
	return dataset.Dataset{
		Provenance:  origin,
		DurationNS:  row.DurationNS,
		ID:          row.ID,
		Format:      row.Format,
		Source:      dataset.Source(row.Source),
		Episodes:    row.Episodes,
		Name:        row.Name,
		DisplayName: row.DisplayName,
		Location:    storage.Location{Artifact: artifactValue(row.ArtifactID), ConnectionID: row.ConnectionID, Bucket: row.Bucket, Prefix: row.Prefix},
	}
}

// episodeCount 原生容器未经语义解析时数量未知，不把文件数当作操作数。
func episodeCount(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}
