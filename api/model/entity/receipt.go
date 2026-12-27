package entity

import "time"

// Receipt 按工作台、调用方和操作隔离幂等键；Digest 用于拒绝同键异参。
type Receipt struct {
	WorkspaceID string    `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	Subject     string    `gorm:"column:subject;type:text;primaryKey;not null"`
	Operation   string    `gorm:"column:operation;type:text;primaryKey;not null"`
	Key         string    `gorm:"column:key;type:text;primaryKey;not null"`
	Digest      string    `gorm:"column:digest;type:text;not null"`
	Response    []byte    `gorm:"column:response;type:bytea"` // 保留首次响应字节，避免 JSONB 重排与格式化。
	ExpiresAt   time.Time `gorm:"column:expires_at;type:timestamptz;not null;index:pilas_receipts_expiry"`
}

// TableName 返回 pilas_receipts 表名。
func (Receipt) TableName() string {
	return "pilas_receipts"
}
