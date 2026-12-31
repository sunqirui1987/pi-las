// 本文件保存成员不可变的数据接入计划，不复制录制正文或云端路径。
package entity

import "time"

// TrainingPlan 的清单是不可变的下载参数，数据集删除后保留历史但无法再获取文件。
type TrainingPlan struct {
	WorkspaceID string    `gorm:"column:workspace_id;type:text;primaryKey;index:pilas_training_owner,priority:1"`
	ID          string    `gorm:"column:id;type:text;primaryKey"`
	Subject     string    `gorm:"column:subject;type:text;not null;index:pilas_training_owner,priority:2"`
	CreatedAt   time.Time `gorm:"column:created_at;type:timestamptz;not null;index:pilas_training_owner,priority:3"`
	APIKeyID    *string   `gorm:"column:api_key_id;type:text"`
	Manifest    []byte    `gorm:"column:manifest;type:jsonb;not null"`
}

// TableName 返回训练接入计划表名。
func (TrainingPlan) TableName() string {
	return "pilas_training_plans"
}
