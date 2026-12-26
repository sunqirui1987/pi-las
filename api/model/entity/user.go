package entity

import "time"

// User 保存统一控制台账号及其平台角色；邮箱用于登录，全局唯一。
type User struct {
	ID            string     `gorm:"column:id;type:text;primaryKey"`
	Email         string     `gorm:"column:email;type:varchar(254);not null;uniqueIndex"`
	Name          string     `gorm:"column:name;type:varchar(80);not null"`
	Role          string     `gorm:"column:role;type:text;not null;uniqueIndex:pilas_platform_admin,where:role = 'platform_admin';check:pilas_account_role,role IN ('platform_admin','user')"`
	Disabled      bool       `gorm:"column:disabled;not null;default:false"`
	PasswordHash  []byte     `gorm:"column:password_hash;type:bytea;not null"`
	AuthKey       *string    `gorm:"column:auth_key;type:char(64);uniqueIndex"`
	AuthExpiresAt *time.Time `gorm:"column:auth_expires_at;check:pilas_user_auth_pair,(auth_key IS NULL) = (auth_expires_at IS NULL)"`
	CreatedAt     time.Time  `gorm:"column:created_at;not null"`
}

// TableName 返回统一账号表名。
func (User) TableName() string {
	return "pilas_users"
}
