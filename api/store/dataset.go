package store

import (
	"context"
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
	row := entity.Dataset{
		WorkspaceID:  workspaceID,
		Source:       string(item.Source),
		Episodes:     item.Episodes,
		ID:           item.ID,
		Name:         item.Name,
		DisplayName:  item.DisplayName,
		Format:       entity.DatasetFormat,
		ConnectionID: item.Location.ConnectionID,
		Bucket:       item.Location.Bucket,
		Prefix:       item.Location.Prefix,
	}
	if err := r.database.Session(ctx).Create(&row).Error; err != nil {
		return datasetNameError("登记数据集", err)
	}
	return nil
}

// BindDataset 只替换未绑定记录的来源；并发请求最多一个提交成功。
func (r *DatasetRepository) BindDataset(ctx context.Context, workspaceID, datasetID string, location storage.Location, episodes int) error {
	result := r.database.Session(ctx).Model(&entity.Dataset{}).
		Where("workspace_id = ? AND id = ? AND source = ?", workspaceID, datasetID, dataset.SourceUnbound).
		Updates(map[string]any{
			"source":        string(dataset.SourceKodo),
			"episodes":      episodes,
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

// Dataset 按工作空间查找共享登记。
func (r *DatasetRepository) Dataset(ctx context.Context, workspaceID, datasetID string) (dataset.Dataset, error) {
	var row entity.Dataset
	err := r.datasetDirectory(ctx, workspaceID).Where("id = ?", datasetID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return dataset.Dataset{}, notFound("dataset_id")
	}
	if err != nil {
		return dataset.Dataset{}, databaseError("读取数据集", err)
	}
	return r.attachResult(ctx, workspaceID, datasetFromEntity(row))
}

// Datasets 按名称筛选当前工作台，搜索中的下划线按字面匹配。
func (r *DatasetRepository) Datasets(ctx context.Context, workspaceID, query string) ([]dataset.Dataset, error) {
	statement := r.datasetDirectory(ctx, workspaceID)
	if query != "" {
		statement = statement.Where("(strpos(lower(name), lower(?)) > 0 OR strpos(lower(display_name), lower(?)) > 0)", query, query)
	}
	var rows []entity.Dataset
	if err := statement.Order("name ASC").Order("id ASC").Find(&rows).Error; err != nil {
		return nil, databaseError("列出数据集", err)
	}
	items := make([]dataset.Dataset, 0, len(rows))
	var resultIDs []string
	if err := r.database.Session(ctx).Model(&entity.DatasetResult{}).Where("workspace_id = ?", workspaceID).Pluck("dataset_id", &resultIDs).Error; err != nil {
		return nil, databaseError("读取结果登记标记", err)
	}
	results := make(map[string]bool, len(resultIDs))
	for _, id := range resultIDs {
		results[id] = true
	}
	for _, row := range rows {
		item := datasetFromEntity(row)
		item.IsResult = results[row.ID]
		items = append(items, item)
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
	return dataset.Dataset{
		ID:          row.ID,
		Source:      dataset.Source(row.Source),
		Episodes:    row.Episodes,
		Name:        row.Name,
		DisplayName: row.DisplayName,
		Location:    storage.Location{ConnectionID: row.ConnectionID, Bucket: row.Bucket, Prefix: row.Prefix},
	}
}
