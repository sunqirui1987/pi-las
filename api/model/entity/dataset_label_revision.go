// 本文件只记录编辑前的云端清单引用，供已发布训练版本按标注摘要读取。
package entity

// DatasetLabelRevision 按数据集隔离同一标注摘要，随登记一起删除。
type DatasetLabelRevision struct {
	WorkspaceID string    `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	DatasetID   string    `gorm:"column:dataset_id;type:text;primaryKey;not null"`
	Labels      string    `gorm:"column:labels;type:text;primaryKey;not null;check:length(labels) = 64"`
	File        CloudFile `gorm:"embedded"`
	Dataset     Dataset   `gorm:"foreignKey:WorkspaceID,DatasetID;references:WorkspaceID,ID;constraint:OnDelete:CASCADE"`
}

// TableName 返回历史标注清单索引表名。
func (DatasetLabelRevision) TableName() string {
	return "pilas_dataset_label_revisions"
}
