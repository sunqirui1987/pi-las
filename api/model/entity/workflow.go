package entity

import (
	"encoding/json"

	"gorm.io/gorm"
)

// Workflow 保存可编辑草稿与最新版本指针。Graph 不包含画布视图或运行状态。
type Workflow struct {
	WorkspaceID string          `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	ID          string          `gorm:"column:id;type:text;primaryKey;not null"`
	Name        string          `gorm:"column:name;type:text;not null"`
	Revision    int             `gorm:"column:revision;type:integer;not null;check:pilas_workflow_revision_check,revision > 0"`
	Latest      int             `gorm:"column:latest;type:integer;not null;default:0"`
	DeletedAt   gorm.DeletedAt  `gorm:"column:deleted_at;type:timestamptz"`
	Graph       json.RawMessage `gorm:"column:graph;type:jsonb;not null"`
}

// TableName 返回 pilas_workflows 表名。
func (Workflow) TableName() string {
	return "pilas_workflows"
}
