// 本文件定义管理员签发的一次性成员邀请记录。
package entity

import "time"

// Invitation 保存邀请摘要和审计字段，不保存可重放的明文令牌。
type Invitation struct {
	Digest     string     `gorm:"column:digest;type:char(64);primaryKey"`
	Email      string     `gorm:"column:email;type:varchar(254);not null"`
	IssuedBy   string     `gorm:"column:issued_by;type:text;not null"`
	Issuer     *User      `gorm:"foreignKey:IssuedBy;references:ID;constraint:pilas_invitation_issuer_fk,OnDelete:RESTRICT"`
	ExpiresAt  time.Time  `gorm:"column:expires_at;not null"`
	CreatedAt  time.Time  `gorm:"column:created_at;not null"`
	AcceptedAt *time.Time `gorm:"column:accepted_at"`
}

// TableName 返回邀请实体对应的独立表名。
func (Invitation) TableName() string {
	return "pilas_invitations"
}
