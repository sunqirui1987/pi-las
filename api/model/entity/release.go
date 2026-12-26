// 本文件保存每个快速上传批次的输入修订、租约与唯一冻结结果。
package entity

import (
	"encoding/json"
	"time"
)

// Release 使用账号和数据集复合主键，首版每个上传批次只能冻结一次。
type Release struct {
	Project   string          `gorm:"column:project;type:text;primaryKey;not null"`
	DatasetID string          `gorm:"column:dataset_id;type:text;primaryKey;not null"`
	Dataset   *Dataset        `gorm:"belongsTo:1;foreignKey:Project,DatasetID;references:Project,ID;constraint:pilas_release_dataset_fk,OnDelete:RESTRICT"`
	Plan      json.RawMessage `gorm:"column:plan;type:jsonb;not null"`
	Candidate json.RawMessage `gorm:"column:candidate;type:jsonb"`
	Revision  string          `gorm:"column:revision;type:text;not null"`
	Decisions json.RawMessage `gorm:"column:decisions;type:jsonb"`
	Sources   json.RawMessage `gorm:"column:sources;type:jsonb;not null"`
	Status    string          `gorm:"column:status;type:text;not null;index:release_queue;check:release_status,status IN ('QUEUED','RUNNING','REVIEW','REJECTED','FAILED','READY','FROZEN')"`
	Stage     string          `gorm:"column:stage;type:text;not null"`
	Lease     string          `gorm:"column:lease;type:text;not null"`
	Until     *time.Time      `gorm:"column:lease_until;index:release_queue"`
	Report    json.RawMessage `gorm:"column:report;type:jsonb"`
	Digest    string          `gorm:"column:digest;type:text;not null;check:release_verified,status NOT IN ('READY','FROZEN') OR (length(digest)=64 AND report IS NOT NULL AND artifact IS NOT NULL)"`
	Artifact  json.RawMessage `gorm:"column:artifact;type:jsonb"`
	FrozenAt  *time.Time      `gorm:"column:frozen_at;check:release_frozen,(status='FROZEN')=(frozen_at IS NOT NULL)"`
	CreatedAt time.Time       `gorm:"column:created_at;not null"`
}

// TableName 返回快速交付记录表名。
func (Release) TableName() string {
	return "pilas_releases"
}
