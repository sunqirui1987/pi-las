package entity

import (
	"encoding/json"
)

// Snapshot 固定录制位置、完整成员和对象修订，算子独立测试也固定同样的完整输入。
type Snapshot struct {
	WorkspaceID  string          `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	ID           string          `gorm:"column:id;type:text;primaryKey;not null"`
	DatasetID    string          `gorm:"column:dataset_id;type:text;not null"`
	ConnectionID string          `gorm:"column:connection_id;type:text;not null;default:''"`
	Bucket       string          `gorm:"column:bucket;type:text;not null;default:''"`
	Prefix       string          `gorm:"column:prefix;type:text;not null;default:''"`
	Members      json.RawMessage `gorm:"column:members;type:jsonb;not null"`
	Dataset      *Dataset        `gorm:"belongsTo:1;foreignKey:WorkspaceID,DatasetID;references:WorkspaceID,ID;constraint:pilas_snapshot_dataset_fk,OnDelete:RESTRICT"`
}

// TableName 返回 pilas_snapshots 表名。
func (Snapshot) TableName() string {
	return "pilas_snapshots"
}
