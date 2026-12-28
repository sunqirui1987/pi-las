// 本文件保存发布后不可修改的工作节点版本。
package entity

// WorkNodeVersion 保存节点步骤、映射和参数声明，不保存运行数据。
type WorkNodeVersion struct {
	WorkspaceID string   `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	NodeID      string   `gorm:"column:node_id;type:text;primaryKey;not null"`
	Version     int      `gorm:"column:version;type:int;primaryKey;autoIncrement:false;not null"`
	Name        string   `gorm:"column:name;type:text;not null"`
	Spec        []byte   `gorm:"column:spec;type:jsonb;not null"`
	Node        WorkNode `gorm:"foreignKey:WorkspaceID,NodeID;references:WorkspaceID,ID;constraint:OnDelete:RESTRICT"`
}

// TableName 返回工作节点版本表名。
func (WorkNodeVersion) TableName() string {
	return "pilas_work_node_versions"
}
