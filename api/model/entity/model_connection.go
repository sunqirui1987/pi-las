// 本文件定义共享工作台保存的 OpenAI 兼容连接。
package entity

// ModelConnection 仅保存地址、加密凭证、当前修订和示例模型 ID。
type ModelConnection struct {
	WorkspaceID  string `gorm:"column:workspace_id;type:text;primaryKey;check:pilas_model_connection_workspace,workspace_id = 'workspace'"`
	BaseURL      string `gorm:"column:base_url;type:text;not null"`
	Credentials  []byte `gorm:"column:credentials;type:bytea;not null"`
	DefaultModel string `gorm:"column:default_model;type:text;not null;default:''"`
	Revision     string `gorm:"column:revision;type:text;not null"`
}

// TableName 返回模型连接设置表名。
func (ModelConnection) TableName() string {
	return "pilas_model_connections"
}
