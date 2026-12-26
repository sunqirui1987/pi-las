package entity

import (
	"encoding/json"
)

// Snapshot 固定录制位置、完整成员和对象修订，即使模型测试只选一个 Episode。
type Snapshot struct {
	Project      string          `gorm:"column:project;type:text;primaryKey;not null"`
	ID           string          `gorm:"column:id;type:text;primaryKey;not null"`
	DatasetID    string          `gorm:"column:dataset_id;type:text;not null"`
	ConnectionID string          `gorm:"column:connection_id;type:text;not null;default:''"`
	Bucket       string          `gorm:"column:bucket;type:text;not null;default:''"`
	Prefix       string          `gorm:"column:prefix;type:text;not null;default:''"`
	Members      json.RawMessage `gorm:"column:members;type:jsonb;not null"`
	Dataset      *Dataset        `gorm:"belongsTo:1;foreignKey:Project,DatasetID;references:Project,ID;constraint:pilas_snapshot_dataset_fk,OnDelete:RESTRICT"`
}

// TableName 返回 pilas_snapshots 表名。
func (Snapshot) TableName() string {
	return "pilas_snapshots"
}
