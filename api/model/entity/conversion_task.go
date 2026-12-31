// 本文件只声明转换任务的持久化检查点。
package entity

import "time"

// ConversionTask 按工作台和录制修订去重，租约令牌用于拒绝过期执行者结算。
type ConversionTask struct {
	Subject     string     `gorm:"column:subject;type:text;not null"`
	WorkspaceID string     `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	Revision    string     `gorm:"column:revision;type:text;primaryKey;not null"`
	Input       Recording  `gorm:"foreignKey:WorkspaceID,Revision;references:WorkspaceID,ID;constraint:OnDelete:CASCADE"`
	State       string     `gorm:"column:state;type:text;not null;index:pilas_conversion_queue,priority:1;check:pilas_conversion_state,state IN ('QUEUED','RUNNING','FAILED','READY')"`
	Lease       string     `gorm:"column:lease;type:text;not null;check:pilas_conversion_lease,(state = 'RUNNING' AND lease <> '' AND lease_until IS NOT NULL) OR (state <> 'RUNNING' AND lease = '' AND lease_until IS NULL)"`
	LeaseUntil  *time.Time `gorm:"column:lease_until;type:timestamptz;index:pilas_conversion_queue,priority:2"`
	Attempts    int        `gorm:"column:attempts;type:integer;not null;check:pilas_conversion_attempts,attempts >= 0"`
	Failure     string     `gorm:"column:failure;type:text;not null"`
	QueuedAt    time.Time  `gorm:"column:queued_at;type:timestamptz;not null;index:pilas_conversion_queue,priority:3"`
}

// TableName 返回录制转换任务表。
func (ConversionTask) TableName() string {
	return "pilas_conversion_tasks"
}
