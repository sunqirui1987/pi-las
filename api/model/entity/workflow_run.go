// 本文件保存固定运行输入和数据库租约。
package entity

import "time"

// WorkflowRun 固定发布版本、发起人、输入与运行状态。
type WorkflowRun struct {
	WorkspaceID    string          `gorm:"column:workspace_id;type:text;primaryKey;not null;index:pilas_workflow_claim,priority:1;index:pilas_workflow_history,priority:1"`
	ID             string          `gorm:"column:id;type:text;primaryKey;not null"`
	WorkflowID     string          `gorm:"column:workflow_id;type:text;not null;index:pilas_workflow_history,priority:2"`
	ReleaseVersion int             `gorm:"column:version;type:int;not null"`
	Subject        string          `gorm:"column:subject;type:text;not null;index:pilas_workflow_history,priority:3"`
	InputID        string          `gorm:"column:input_id;type:text;not null"`
	ResultID       string          `gorm:"column:result_id;type:text;not null"`
	Snapshot       []byte          `gorm:"column:snapshot;type:jsonb;not null"`
	Status         string          `gorm:"column:status;type:text;not null;index:pilas_workflow_claim,priority:2;check:pilas_workflow_run_status,status IN ('PENDING','RUNNING','COMPLETED','FAILED')"`
	Code           string          `gorm:"column:code;type:text;not null"`
	RequestID      string          `gorm:"column:request_id;type:text;not null"`
	StartedAt      time.Time       `gorm:"column:started_at;type:timestamptz;not null;index:pilas_workflow_history,priority:4"`
	EndedAt        *time.Time      `gorm:"column:ended_at;type:timestamptz"`
	NextAt         time.Time       `gorm:"column:next_at;type:timestamptz;not null;index:pilas_workflow_claim,priority:3"`
	DeadlineAt     time.Time       `gorm:"column:deadline_at;type:timestamptz;not null"`
	Lease          string          `gorm:"column:lease;type:text;not null"`
	Release        WorkflowRelease `gorm:"foreignKey:WorkspaceID,WorkflowID,ReleaseVersion;references:WorkspaceID,WorkflowID,Version;constraint:OnDelete:RESTRICT"`
}

// TableName 返回流程运行表名。
func (WorkflowRun) TableName() string { return "pilas_workflow_runs" }
