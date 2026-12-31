// 本文件保存批次的操作人、固定计划和分区统计，不存储文件或完整目录清单。
package entity

import "time"

// DatasetBatch 按批次编号隔离目录扫描和工作流回执，分区登记仍属共享工作台。
type DatasetBatch struct {
	WorkspaceID  string    `gorm:"column:workspace_id;type:text;primaryKey;index:pilas_batches_owner,priority:1"`
	ID           string    `gorm:"column:id;type:text;primaryKey"`
	Subject      string    `gorm:"column:subject;type:text;not null;index:pilas_batches_owner,priority:2"`
	CreatedAt    time.Time `gorm:"column:created_at;type:timestamptz;not null;index:pilas_batches_owner,priority:3"`
	Name         string    `gorm:"column:name;type:text;not null"`
	ConnectionID string    `gorm:"column:connection_id;type:text;not null"`
	Bucket       string    `gorm:"column:bucket;type:text;not null"`
	Prefix       string    `gorm:"column:prefix;type:text;not null"`
	Workflow     string    `gorm:"column:workflow;type:text;not null"`
	Revision     int       `gorm:"column:revision;type:bigint;not null"`
	TargetBucket string    `gorm:"column:target_bucket;type:text;not null"`
	TargetPrefix string    `gorm:"column:target_prefix;type:text;not null"`
	Target       string    `gorm:"column:target;type:text;not null"`
	Scanned      bool      `gorm:"column:scanned;not null"`
	Total        int64     `gorm:"column:total;type:bigint;not null"`
	Completed    int64     `gorm:"column:completed;type:bigint;not null"`
	Failed       int64     `gorm:"column:failed;type:bigint;not null"`
	Bytes        int64     `gorm:"column:bytes;type:bigint;not null"`
	Episodes     int64     `gorm:"column:episodes;type:bigint;not null"`
}

// TableName 返回数据集批次表。
func (DatasetBatch) TableName() string {
	return "pilas_dataset_batches"
}
