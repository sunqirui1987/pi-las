// 本文件只参与现有数据库结构校验，工作节点由 Go 代码定义。
package entity

// WorkNode 描述现有表结构，工作流不在此读写节点。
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
