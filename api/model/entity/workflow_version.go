package entity

import (
	"encoding/json"
)

// WorkflowVersion 保存不可变图，版本号在同一工作台和工作流内递增。
type WorkflowVersion struct {
	WorkspaceID string          `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	WorkflowID  string          `gorm:"column:workflow_id;type:text;primaryKey;not null"`
	Version     int             `gorm:"column:version;type:integer;primaryKey;autoIncrement:false;not null;check:pilas_version_number_check,version > 0"`
	Graph       json.RawMessage `gorm:"column:graph;type:jsonb;not null"`
	Workflow    *Workflow       `gorm:"belongsTo:1;foreignKey:WorkspaceID,WorkflowID;references:WorkspaceID,ID;constraint:pilas_version_workflow_fk,OnDelete:RESTRICT"`
}

// TableName 返回 pilas_versions 表名。
func (WorkflowVersion) TableName() string {
	return "pilas_versions"
}
