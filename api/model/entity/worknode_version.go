// 本文件只参与现有数据库结构校验，工作节点由 Go 代码定义。
package entity

// WorkNodeVersion 描述现有表结构，工作流不在此读写节点。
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
