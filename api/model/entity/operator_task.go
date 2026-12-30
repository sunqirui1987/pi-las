// 本文件定义独立算子任务，不引用工作流、数据集或结果区。
package entity

import "time"

// OperatorTask 保存算子 ID、授权范围、租约和可恢复执行检查点。
type OperatorTask struct {
	WorkspaceID        string     `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	ID                 string     `gorm:"column:id;type:text;primaryKey;not null"`
	CenterBatch        *string    `gorm:"column:center_batch;type:text"`
	Subject            string     `gorm:"column:subject;type:text;not null"`
	Purpose            string     `gorm:"column:purpose;type:text;not null"`
	OperatorID         string     `gorm:"column:operator_id;type:text;not null"`
	ConnectionRevision string     `gorm:"column:connection_revision;type:text;not null"`
	ConfigRevision     string     `gorm:"column:config_revision;type:text;not null"`
	NextPollAt         time.Time  `gorm:"column:next_poll_at;type:timestamptz;not null;index:pilas_operator_task_claim,priority:4"`
	DeadlineAt         time.Time  `gorm:"column:deadline_at;type:timestamptz;not null"`
	Status             string     `gorm:"column:status;type:text;not null;index:pilas_operator_task_claim,priority:1;check:pilas_operator_task_status,status IN ('PENDING','RUNNING','COMPLETED','FAILED','TIMEOUT')"`
	Input              []byte     `gorm:"column:input;type:bytea;not null"`
	Output             []byte     `gorm:"column:output;type:bytea"`
	Code               string     `gorm:"column:code;type:text;not null"`
	Message            string     `gorm:"column:message;type:text;not null"`
	RequestID          string     `gorm:"column:request_id;type:text;not null"`
	SubmittedAt        time.Time  `gorm:"column:submitted_at;type:timestamptz;not null;index:pilas_operator_task_claim,priority:3"`
	EndedAt            *time.Time `gorm:"column:ended_at;type:timestamptz"`
	LeaseToken         string     `gorm:"column:lease_token;type:text;not null"`
	LeaseUntil         *time.Time `gorm:"column:lease_until;type:timestamptz;index:pilas_operator_task_claim,priority:2"`
	Dispatched         bool       `gorm:"column:dispatched;type:bool;not null"`
	UpstreamID         string     `gorm:"column:upstream_id;type:text;not null"`
}

// TableName 返回独立任务的 PostgreSQL 表名。
func (OperatorTask) TableName() string {
	return "pilas_operator_tasks"
}
