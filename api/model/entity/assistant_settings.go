package entity

// AssistantSettings 保存全平台唯一AI智能体连接；密钥字段只保存服务端加密后的值。
type AssistantSettings struct {
	ID            string `gorm:"column:id;type:text;primaryKey;check:pilas_assistant_settings_singleton,id = 'platform'"`
	Revision      string `gorm:"column:revision;type:text;not null"`
	BaseURL       string `gorm:"column:base_url;type:text;not null"`
	AgentID       string `gorm:"column:agent_id;type:text;not null"`
	Version       int    `gorm:"column:version;type:integer;not null;check:pilas_assistant_settings_version,version > 0"`
	EnvironmentID string `gorm:"column:environment_id;type:text;not null"`
	Credentials   []byte `gorm:"column:credentials;type:bytea;not null"`
}

// TableName 返回平台AI智能体配置表名。
func (AssistantSettings) TableName() string {
	return "pilas_assistant_settings"
}
