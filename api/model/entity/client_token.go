package entity

import "time"

// ClientToken 保存工作台客户 API Key 的摘要，所有令牌使用同一客户权限。
type ClientToken struct {
	ID          string    `gorm:"column:id;type:text;primaryKey"`
	WorkspaceID string    `gorm:"column:workspace_id;type:text;not null;index"`
	Name        string    `gorm:"column:name;type:varchar(80);not null"`
	Digest      string    `gorm:"column:digest;type:char(64);not null;uniqueIndex"`
	CreatedAt   time.Time `gorm:"column:created_at;not null"`
}

// TableName 返回客户令牌表。
func (ClientToken) TableName() string {
	return "pilas_client_tokens"
}
