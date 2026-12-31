// 本文件声明由转换器生成的标准目录，每个文件均有独立的长度和摘要。
package entity

// DatasetFile 与任务就绪状态在同一事务中发布，读取目录时不加载正文。
type DatasetFile struct {
	// CloudFile 固定不可变对象和内容摘要。
	CloudFile    `gorm:"embedded"`
	WorkspaceID  string `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	TaskRevision string `gorm:"column:revision;type:text;primaryKey;not null"`
	Path         string `gorm:"column:path;type:text;primaryKey;not null"`

	Task ConversionTask `gorm:"foreignKey:WorkspaceID,TaskRevision;references:WorkspaceID,Revision;constraint:OnDelete:CASCADE"`
}

// TableName 返回标准文件表。
func (DatasetFile) TableName() string {
	return "pilas_dataset_files"
}
