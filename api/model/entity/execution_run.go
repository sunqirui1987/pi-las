// 本文件定义正式数据集运行及其租约。
package entity

import (
	"encoding/json"
	"time"
)

// ExecutionRun 固定原始调用方、版本、输入快照与结果区；私有位置仅供执行器使用。
type ExecutionRun struct {
	WorkspaceID     string           `gorm:"column:workspace_id;type:text;primaryKey;not null;index:pilas_execution_history,priority:1"`
	ID              string           `gorm:"column:id;type:text;primaryKey;not null"`
	Kind            string           `gorm:"column:kind;type:text;not null;check:pilas_execution_kind,kind IN ('WORKFLOW', 'OPERATOR', 'TEST')"`
	Source          string           `gorm:"column:source;type:text;not null"`
	CreatedBy       string           `gorm:"column:created_by;type:text;not null"`
	WorkflowID      *string          `gorm:"column:workflow_id;type:text;index:pilas_execution_history,priority:2"`
	WorkflowVersion *int             `gorm:"column:workflow_version;type:integer"`
	OperatorID      string           `gorm:"column:operator_id;type:text;not null"`
	OperatorVersion string           `gorm:"column:operator_version;type:text;not null"`
	SnapshotID      string           `gorm:"column:snapshot_id;type:text;not null"`
	TargetID        string           `gorm:"column:target_id;type:text;not null"`
	Target          json.RawMessage  `gorm:"column:target;type:jsonb;not null"`
	Status          string           `gorm:"column:status;type:text;not null;index:pilas_execution_schedule,priority:1;check:pilas_execution_status,status IN ('QUEUED', 'RUNNING', 'SUCCEEDED', 'FAILED')"`
	LeaseToken      *string          `gorm:"column:lease_token;type:text"`
	LeaseUntil      *time.Time       `gorm:"column:lease_until;type:timestamptz;index:pilas_execution_schedule,priority:2"`
	CreatedAt       time.Time        `gorm:"column:created_at;type:timestamptz;not null;index:pilas_execution_schedule,priority:3;index:pilas_execution_history,priority:3,sort:desc"`
	Output          json.RawMessage  `gorm:"column:output;type:jsonb"`
	Failure         json.RawMessage  `gorm:"column:failure;type:jsonb"`
	Version         *WorkflowVersion `gorm:"belongsTo:1;foreignKey:WorkspaceID,WorkflowID,WorkflowVersion;references:WorkspaceID,WorkflowID,Version;constraint:pilas_execution_version_fk,OnDelete:RESTRICT"`
	Input           *Snapshot        `gorm:"belongsTo:1;foreignKey:WorkspaceID,SnapshotID;references:WorkspaceID,ID;constraint:pilas_execution_snapshot_fk,OnDelete:RESTRICT"`
	ResultTarget    *Dataset         `gorm:"belongsTo:1;foreignKey:WorkspaceID,TargetID;references:WorkspaceID,ID;constraint:pilas_execution_target_fk,OnDelete:RESTRICT"`
}

// TableName 返回正式运行的表名。
func (ExecutionRun) TableName() string {
	return "pilas_execution_runs"
}
