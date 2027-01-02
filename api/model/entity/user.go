// 本文件定义工作台账号、角色和独立登录凭证。
package entity

import "time"

// User 保存统一控制台账号及其平台角色；邮箱用于登录，全局唯一。
type User struct {
	ID           string    `gorm:"column:id;type:text;primaryKey"`
	Email        string    `gorm:"column:email;type:varchar(254);not null;uniqueIndex"`
	Name         string    `gorm:"column:name;type:varchar(80);not null"`
	Role         string    `gorm:"column:role;type:text;not null;check:pilas_account_role,role IN ('platform_admin','user')"`
	Disabled     bool      `gorm:"column:disabled;not null;default:false"`
	PasswordHash []byte    `gorm:"column:password_hash;type:bytea;not null"`
	CreatedAt    time.Time `gorm:"column:created_at;not null"`
}

// TableName 返回统一账号表名。
func (User) TableName() string {
	return "pilas_users"
}

// AuthKey 每次登录单独签发，数据库只保存随机凭证的摘要。
type AuthKey struct {
	Digest    string    `gorm:"column:digest;type:char(64);primaryKey"`
	UserID    string    `gorm:"column:user_id;type:text;not null;index"`
	User      User      `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
	ExpiresAt time.Time `gorm:"column:expires_at;not null;index"`
}

// TableName 返回登录凭证表。
func (AuthKey) TableName() string { return "pilas_auth_keys" }
