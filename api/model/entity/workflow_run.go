// 本文件保存固定运行输入和数据库租约。
package entity

import "time"

// WorkflowRun 固定画布快照、发起人、输入与运行状态。
type WorkflowRun struct {
	WorkspaceID    string          `gorm:"column:workspace_id;type:text;primaryKey;not null;uniqueIndex:pilas_workflow_successor,priority:1;index:pilas_workflow_claim,priority:1;index:pilas_workflow_history,priority:1;uniqueIndex:pilas_workflow_active,priority:1,where:ended_at IS NULL"`
	ID             string          `gorm:"column:id;type:text;primaryKey;not null"`
	WorkflowID     string          `gorm:"column:workflow_id;type:text;not null;index:pilas_workflow_history,priority:2;uniqueIndex:pilas_workflow_active,priority:2"`
	ReleaseVersion int             `gorm:"column:version;type:int;not null"`
	Revision       int             `gorm:"column:revision;type:int;not null"`
	CenterBatch    *string         `gorm:"column:center_batch;type:text"`
	Subject        string          `gorm:"column:subject;type:text;not null;index:pilas_workflow_history,priority:3;uniqueIndex:pilas_workflow_active,priority:3"`
	Mode           string          `gorm:"column:mode;type:text;not null;check:pilas_workflow_run_mode,mode IN ('all','node','through')"`
	TargetNodeID   string          `gorm:"column:target_node_id;type:text;not null"`
	InputID        string          `gorm:"column:input_id;type:text;not null"`
	ResultID       string          `gorm:"column:result_id;type:text;not null"`
	Snapshot       []byte          `gorm:"column:snapshot;type:jsonb;not null"`
	Status         string          `gorm:"column:status;type:text;not null;index:pilas_workflow_claim,priority:2;check:pilas_workflow_run_status,(status IN ('PENDING','RUNNING') AND ended_at IS NULL) OR (status IN ('COMPLETED','FAILED') AND ended_at IS NOT NULL)"`
	Code           string          `gorm:"column:code;type:text;not null"`
	RequestID      string          `gorm:"column:request_id;type:text;not null"`
	StartedAt      time.Time       `gorm:"column:started_at;type:timestamptz;not null;index:pilas_workflow_history,priority:4"`
	EndedAt        *time.Time      `gorm:"column:ended_at;type:timestamptz"`
	NextAt         time.Time       `gorm:"column:next_at;type:timestamptz;not null;index:pilas_workflow_claim,priority:3"`
	DeadlineAt     time.Time       `gorm:"column:deadline_at;type:timestamptz;not null"`
	Lease          string          `gorm:"column:lease;type:text;not null"`
	ResumeID       *string         `gorm:"column:resume_id;type:text;uniqueIndex:pilas_workflow_successor,priority:2"`
	Origin         *WorkflowRun    `gorm:"foreignKey:WorkspaceID,ResumeID;references:WorkspaceID,ID;constraint:OnDelete:RESTRICT"`
	Release        WorkflowRelease `gorm:"foreignKey:WorkspaceID,WorkflowID,ReleaseVersion;references:WorkspaceID,WorkflowID,Version;constraint:OnDelete:RESTRICT"`
}

// TableName 返回流程运行表名。
func (WorkflowRun) TableName() string { return "pilas_workflow_runs" }
