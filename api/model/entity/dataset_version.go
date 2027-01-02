// 本文件保存结果数据集的云端清单引用，不保存示范或标注正文。
package entity

// DatasetVersion 持久化共享结果，不包含私有运行编号或操作人。
type DatasetVersion struct {
	WorkspaceID string  `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	DatasetID   string  `gorm:"column:dataset_id;type:text;primaryKey;not null"`
	Snapshot    []byte  `gorm:"column:snapshot;type:jsonb;not null"`
	Dataset     Dataset `gorm:"foreignKey:WorkspaceID,DatasetID;references:WorkspaceID,ID;constraint:OnDelete:CASCADE"`
}

// TableName 返回结果索引表名。
func (DatasetVersion) TableName() string { return "pilas_dataset_versions" }
