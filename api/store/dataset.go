package store

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"gorm.io/gorm"
)

// DatasetRepository 将项目内的登记与不可变快照保存到独立表中。
type DatasetRepository struct {
	database *Database
}

var _ dataset.Repository = (*DatasetRepository)(nil)

// NewDatasetRepository 注入回执和各业务仓储共用的数据库事务边界。
func NewDatasetRepository(database *Database) *DatasetRepository {
	return &DatasetRepository{database: database}
}

// InsertDataset 在当前事务登记目录；项目重名由数据库唯一索引裁决。
func (r *DatasetRepository) InsertDataset(ctx context.Context, projectID string, item dataset.Dataset) error {
	row := entity.Dataset{
		Project:             projectID,
		Source:              string(item.Source),
		Episodes:            item.Episodes,
		ID:                  item.ID,
		Name:                item.Name,
		DisplayName:         item.DisplayName,
		Format:              string(item.Format),
		ConnectionID:        item.Location.ConnectionID,
		Bucket:              item.Location.Bucket,
		Prefix:              item.Location.Prefix,
		PublishedSnapshotID: item.PublishedSnapshotID,
	}
	if err := r.database.Session(ctx).Create(&row).Error; err != nil {
		return datasetNameError("登记数据集", err)
	}
	return nil
}

// BindDataset 只替换未绑定记录的来源；并发请求最多一个提交成功。
func (r *DatasetRepository) BindDataset(ctx context.Context, projectID, datasetID string, format dataset.Format, location kodo.Location, episodes int) error {
	result := r.database.Session(ctx).Model(&entity.Dataset{}).
		Where("project = ? AND id = ? AND format = ? AND source = ?", projectID, datasetID, format, dataset.SourceUnbound).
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

// Dataset 查找共享登记；内部预留目标只允许通过 PinTarget 读取。
func (r *DatasetRepository) Dataset(ctx context.Context, projectID, datasetID string) (dataset.Dataset, error) {
	var row entity.Dataset
	err := r.datasetDirectory(ctx, projectID).Where("id = ?", datasetID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return dataset.Dataset{}, notFound("dataset_id")
	}
	if err != nil {
		return dataset.Dataset{}, databaseError("读取数据集", err)
	}
	return datasetFromEntity(row), nil
}

// Datasets 按名称和格式筛选当前项目，搜索中的下划线按字面匹配。
func (r *DatasetRepository) Datasets(ctx context.Context, projectID, query string, format dataset.Format) ([]dataset.Dataset, error) {
	statement := r.datasetDirectory(ctx, projectID)
	if query != "" {
		statement = statement.Where("(strpos(lower(name), lower(?)) > 0 OR strpos(lower(display_name), lower(?)) > 0)", query, query)
	}
	if format != "" {
		statement = statement.Where("format = ?", format)
	}
	var rows []entity.Dataset
	if err := statement.Order("name ASC").Order("id ASC").Find(&rows).Error; err != nil {
		return nil, databaseError("列出数据集", err)
	}
	items := make([]dataset.Dataset, 0, len(rows))
	for _, row := range rows {
		items = append(items, datasetFromEntity(row))
	}
	return items, nil
}

// datasetDirectory 限定可列出、读取和编辑的登记范围，排除运行内部目标。
func (r *DatasetRepository) datasetDirectory(ctx context.Context, projectID string) *gorm.DB {
	return r.database.Session(ctx).Where("project = ? AND strpos(id, ?) <> 1", projectID, dataset.RunTargetIDPrefix)
}

// datasetFromEntity 只投影可供业务使用的目录引用，不返回数据库行。
func datasetFromEntity(row entity.Dataset) dataset.Dataset {
	return dataset.Dataset{
		ID:                  row.ID,
		Source:              dataset.Source(row.Source),
		Episodes:            row.Episodes,
		Name:                row.Name,
		DisplayName:         row.DisplayName,
		Format:              dataset.Format(row.Format),
		Location:            kodo.Location{ConnectionID: row.ConnectionID, Bucket: row.Bucket, Prefix: row.Prefix},
		PublishedSnapshotID: row.PublishedSnapshotID,
		PublishedResult:     row.PublishedSnapshotID != "",
	}
}
