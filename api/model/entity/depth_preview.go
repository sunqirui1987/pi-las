// 本文件固定已核验的深度可视化视频，不保存 LAS 临时地址。
package entity

// DepthPreview 只索引同一工作台内的原始深度任务，多个结果可引用同一文件。
type DepthPreview struct {
	WorkspaceID string       `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	TaskID      string       `gorm:"column:task_id;type:text;primaryKey;not null"`
	File        CloudFile    `gorm:"embedded"`
	Task        OperatorTask `gorm:"foreignKey:WorkspaceID,TaskID;references:WorkspaceID,ID;constraint:OnDelete:CASCADE"`
}

func (DepthPreview) TableName() string { return "pilas_depth_previews" }
