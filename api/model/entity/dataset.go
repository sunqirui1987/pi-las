package entity

// DatasetNameIndex 是工作台内不区分大小写的登记名称唯一索引。
const DatasetNameIndex = "pilas_datasets_unique_name"

// DatasetFormat 是数据库约束接受的固定格式，不参与业务选择。
const DatasetFormat = "LEROBOT_V3"

// Dataset 登记共享工作台的数据目录或待绑定记录，不保存对象正文。
type Dataset struct {
	Source       string `gorm:"column:source;type:text;not null;check:pilas_dataset_binding_state,source IN ('KODO','UNBOUND') AND (source <> 'UNBOUND' OR (episodes IS NULL AND connection_id = '' AND bucket = '' AND prefix = ''))"`
	Episodes     *int   `gorm:"column:episodes;check:pilas_dataset_episode_count,episodes > 0"`
	WorkspaceID  string `gorm:"column:workspace_id;type:text;primaryKey;not null;uniqueIndex:pilas_datasets_unique_name,priority:1"`
	ID           string `gorm:"column:id;type:text;primaryKey;not null"`
	Name         string `gorm:"column:name;type:text;not null;uniqueIndex:pilas_datasets_unique_name,expression:lower(name),priority:2"`
	DisplayName  string `gorm:"column:display_name;type:text;not null"`
	Format       string `gorm:"column:format;type:text;not null;check:pilas_dataset_format,format = 'LEROBOT_V3'"`
	ConnectionID string `gorm:"column:connection_id;type:text;not null"`
	Bucket       string `gorm:"column:bucket;type:text;not null"`
	Prefix       string `gorm:"column:prefix;type:text;not null"`
}

// TableName 返回 pilas_datasets 表名。
func (Dataset) TableName() string {
	return "pilas_datasets"
}
