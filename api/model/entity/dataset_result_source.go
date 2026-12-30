// 本文件登记多来源结果实际引用的原始录制目录，随所属结果删除。
package entity

// DatasetResultSource 固定一个来源的媒体位置，来源登记名称变化不会切换目录。
type DatasetResultSource struct {
	WorkspaceID  string        `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	ResultID     string        `gorm:"column:dataset_id;type:text;primaryKey;not null"`
	SourceID     string        `gorm:"column:source_id;type:text;primaryKey;not null"`
	ConnectionID string        `gorm:"column:connection_id;type:text;not null"`
	Bucket       string        `gorm:"column:bucket;type:text;not null"`
	Prefix       string        `gorm:"column:prefix;type:text;not null"`
	Result       DatasetResult `gorm:"foreignKey:WorkspaceID,ResultID;references:WorkspaceID,DatasetID;constraint:OnDelete:CASCADE"`
}

// TableName 返回共享结果原始录制来源表。
func (DatasetResultSource) TableName() string {
	return "pilas_dataset_result_sources"
}
