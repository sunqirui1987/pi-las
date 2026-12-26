package entity

import "encoding/json"

// OperatorConfig 只保存已上架版本的私有调用配置，通过复合外键限制所属项目和版本。
type OperatorConfig struct {
	Project    string           `gorm:"column:project;type:text;primaryKey;not null"`
	OperatorID string           `gorm:"column:operator_id;type:text;primaryKey;not null"`
	Version    string           `gorm:"column:version;type:text;primaryKey;not null"`
	Endpoint   json.RawMessage  `gorm:"column:endpoint;type:jsonb;not null"`
	Public     *OperatorVersion `gorm:"belongsTo:1;foreignKey:Project,OperatorID,Version;references:Project,OperatorID,Version;constraint:pilas_operator_config_version_fk,OnDelete:RESTRICT"`
}

// TableName 返回私有算子配置表名。
func (OperatorConfig) TableName() string {
	return "pilas_operator_configs"
}
