// 本文件保存运行受理时的不可变画布快照。
package entity

// WorkflowRelease 固定节点引用、参数和连线，不保存运行状态。
type WorkflowRelease struct {
	WorkspaceID string             `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	WorkflowID  string             `gorm:"column:workflow_id;type:text;primaryKey;not null"`
	Version     int                `gorm:"column:version;type:int;primaryKey;autoIncrement:false;not null"`
	Name        string             `gorm:"column:name;type:text;not null"`
	Graph       []byte             `gorm:"column:graph;type:jsonb;not null"`
	Workflow    WorkflowDefinition `gorm:"foreignKey:WorkspaceID,WorkflowID;references:WorkspaceID,ID;constraint:OnDelete:RESTRICT"`
}

// TableName 返回工作流运行快照表名。
func (WorkflowRelease) TableName() string {
	return "pilas_workflow_releases"
}
