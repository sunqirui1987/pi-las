// 本文件定义远端智能体创建的持久化预约。
package entity

// AgentRegistration 按算子版本排他、按管理员幂等键去重，不存连接凭证和提示词。
type AgentRegistration struct {
	Project      string `gorm:"column:project;type:text;primaryKey;uniqueIndex:agent_registration_replay;not null"`
	OperatorID   string `gorm:"column:operator_id;type:text;primaryKey;not null"`
	Version      string `gorm:"column:version;type:text;primaryKey;not null"`
	Author       string `gorm:"column:author;type:text;uniqueIndex:agent_registration_replay;not null"`
	Key          string `gorm:"column:replay_key;type:text;uniqueIndex:agent_registration_replay;not null"`
	Digest       string `gorm:"column:digest;type:text;not null"`
	Completed    bool   `gorm:"column:completed;not null;default:false"`
	Phase        string `gorm:"column:phase;type:text;not null;default:''"`
	AgentID      string `gorm:"column:agent_id;type:text;not null;default:''"`
	AgentVersion int    `gorm:"column:agent_version;not null;default:0"`
	BaseURL      string `gorm:"column:base_url;type:text;not null;default:''"`
	ModelID      string `gorm:"column:model_id;type:text;not null;default:''"`
}

// TableName 返回智能体登记预约表名。
func (AgentRegistration) TableName() string {
	return "pilas_agent_registrations"
}
