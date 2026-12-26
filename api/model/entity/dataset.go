package entity

// DatasetNameIndex 是项目内不区分大小写的登记名称唯一索引。
const DatasetNameIndex = "pilas_datasets_unique_name"

// Dataset 登记共享工作台的数据目录、待绑定记录或保存目标，不保存对象正文。
type Dataset struct {
	Source              string `gorm:"column:source;type:text;not null;default:'';check:pilas_dataset_binding_state,source IN ('','KODO','UPLOAD','TARGET','UNBOUND') AND (source <> 'TARGET' OR episodes IS NULL) AND (source <> 'UNBOUND' OR (episodes IS NULL AND connection_id = '' AND bucket = '' AND prefix = ''))"`
	Episodes            *int   `gorm:"column:episodes;check:pilas_dataset_episode_count,episodes > 0"`
	PublishedSnapshotID string `gorm:"column:published_snapshot_id;type:text;not null;default:''"`
	Project             string `gorm:"column:project;type:text;primaryKey;not null;uniqueIndex:pilas_datasets_unique_name,priority:1"`
	ID                  string `gorm:"column:id;type:text;primaryKey;not null"`
	Name                string `gorm:"column:name;type:text;not null;uniqueIndex:pilas_datasets_unique_name,expression:lower(name),priority:2"`
	DisplayName         string `gorm:"column:display_name;type:text;not null"`
	Format              string `gorm:"column:format;type:text;not null;check:pilas_dataset_format,format = 'LEROBOT_V3'"`
	ConnectionID        string `gorm:"column:connection_id;type:text;not null"`
	Bucket              string `gorm:"column:bucket;type:text;not null"`
	Prefix              string `gorm:"column:prefix;type:text;not null"`
}

// TableName 返回 pilas_datasets 表名。
func (Dataset) TableName() string {
	return "pilas_datasets"
}
