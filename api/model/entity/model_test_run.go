// 本文件定义模型测试的本地执行记录。
package entity

import (
	"encoding/json"
	"time"
)

// ModelTestRun 按工作空间固定算子版本、完整数据集输入和远端写入检查点，不保存密钥或上游事件。
type ModelTestRun struct {
	Project            string           `gorm:"column:project;type:text;primaryKey;not null;index:pilas_model_test_schedule,priority:1"`
	ID                 string           `gorm:"column:id;type:text;primaryKey;not null"`
	OperatorID         string           `gorm:"column:operator_id;type:text;not null;index:pilas_model_test_version,priority:1"`
	Version            string           `gorm:"column:version;type:text;not null;index:pilas_model_test_version,priority:2"`
	CreatedBy          string           `gorm:"column:created_by;type:text;not null"`
	DatasetID          string           `gorm:"column:dataset_id;type:text;not null;default:'';check:pilas_model_test_selection_check,dataset_id <> '' AND sample_id <> '' AND input_revision <> '' AND camera_key <> '' AND snapshot_id <> '' AND target_connection_id <> '' AND target_bucket <> '' AND target_prefix <> ''"`
	SampleID           string           `gorm:"column:sample_id;type:text;not null;default:''"`
	InputRevision      string           `gorm:"column:input_revision;type:text;not null;default:''"`
	CameraKey          string           `gorm:"column:camera_key;type:text;not null;default:''"`
	SnapshotID         string           `gorm:"column:snapshot_id;type:text;not null;default:'';check:pilas_model_test_output_check,(status = 'SUCCEEDED' AND result IS NOT NULL AND jsonb_typeof(result) = 'object') OR (status <> 'SUCCEEDED' AND result IS NULL)"`
	TargetConnectionID string           `gorm:"column:target_connection_id;type:text;not null;default:''"`
	TargetBucket       string           `gorm:"column:target_bucket;type:text;not null;default:''"`
	TargetPrefix       string           `gorm:"column:target_prefix;type:text;not null;default:''"`
	Result             json.RawMessage  `gorm:"column:result;type:jsonb"`
	Status             string           `gorm:"column:status;type:text;not null;index:pilas_model_test_schedule,priority:2"`
	Phase              string           `gorm:"column:phase;type:text;not null"`
	ConnectionRevision string           `gorm:"column:connection_revision;type:text;not null"`
	SessionID          string           `gorm:"column:session_id;type:text;not null"`
	MessageID          string           `gorm:"column:message_id;type:text;not null"`
	Label              string           `gorm:"column:label;type:text;not null"`
	FailureCode        string           `gorm:"column:failure_code;type:text;not null"`
	LeaseToken         string           `gorm:"column:lease_token;type:text;not null"`
	LeaseUntil         *time.Time       `gorm:"column:lease_until;type:timestamptz;index:pilas_model_test_schedule,priority:3"`
	CreatedAt          time.Time        `gorm:"column:created_at;type:timestamptz;not null;index:pilas_model_test_schedule,priority:4"`
	Operator           *OperatorVersion `gorm:"belongsTo:1;foreignKey:Project,OperatorID,Version;references:Project,OperatorID,Version;constraint:pilas_model_test_version_fk,OnDelete:RESTRICT"`
}

// TableName 返回模型测试表名。
func (ModelTestRun) TableName() string {
	return "pilas_model_test_runs"
}
