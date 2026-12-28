// 本文件登记工作节点的编辑者、草稿和已发布版本指针。
package entity

// WorkNode 保存工作台中的一个成员自定义工作节点。
type WorkNode struct {
	WorkspaceID string `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	ID          string `gorm:"column:id;type:text;primaryKey;not null"`
	Creator     string `gorm:"column:creator;type:text;not null"`
	Name        string `gorm:"column:name;type:text;not null"`
	Revision    int    `gorm:"column:revision;type:int;not null"`
	Latest      int    `gorm:"column:latest;type:int;not null"`
	Draft       []byte `gorm:"column:draft;type:jsonb;not null"`
}

// TableName 返回工作节点定义表名。
func (WorkNode) TableName() string {
	return "pilas_work_nodes"
}
