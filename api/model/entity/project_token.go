package entity

import "time"

// ProjectToken 保存统一客户 API Key 的不可重放摘要和显式类别。
type ProjectToken struct {
	ID         string    `gorm:"column:id;type:text;primaryKey"`
	ProjectID  string    `gorm:"column:project_id;type:text;not null;index"`
	Name       string    `gorm:"column:name;type:varchar(80);not null"`
	Digest     string    `gorm:"column:digest;type:char(64);not null;uniqueIndex"`
	ClientType string    `gorm:"column:client_type;type:text;not null;default:'';check:pilas_project_token_client_type,client_type IN ('','client')"`
	Actions    []string  `gorm:"column:actions;type:jsonb;serializer:json;not null" json:"-"`
	CreatedAt  time.Time `gorm:"column:created_at;not null"`
}

// TableName 返回项目令牌表。
func (ProjectToken) TableName() string {
	return "pilas_project_tokens"
}
