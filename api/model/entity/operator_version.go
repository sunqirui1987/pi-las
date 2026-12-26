package entity

import (
	"encoding/json"
	"time"
)

// OperatorVersion 保存公开声明和测试后开放的状态；版本唯一性限定目录范围。
type OperatorVersion struct {
	CreatedBy  *string         `gorm:"column:created_by;type:text;index"`
	Author     *User           `gorm:"belongsTo:1;foreignKey:CreatedBy;references:ID"`
	Project    string          `gorm:"column:project;type:text;primaryKey;not null"`
	OperatorID string          `gorm:"column:operator_id;type:text;primaryKey;not null"`
	Version    string          `gorm:"column:version;type:text;primaryKey;not null"`
	Common     bool            `gorm:"column:common;not null;default:false"`
	Public     json.RawMessage `gorm:"column:public;type:jsonb;not null"`
	CreatedAt  time.Time       `gorm:"column:created_at;type:timestamptz;not null"`
}

// TableName 返回公开算子版本表名。
func (OperatorVersion) TableName() string {
	return "pilas_operator_versions"
}
