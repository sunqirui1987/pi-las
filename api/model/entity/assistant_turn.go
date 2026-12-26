package entity

import (
	"encoding/json"
	"time"
)

// AssistantTurn 保存一条消息的状态与可补发的有界安全事件。
type AssistantTurn struct {
	Project        string                 `gorm:"column:project;primaryKey"`
	ID             string                 `gorm:"column:id;primaryKey"`
	ConversationID string                 `gorm:"column:conversation_id;not null"`
	WorkflowID     string                 `gorm:"column:workflow_id;not null"`
	UserID         string                 `gorm:"column:user_id;not null"`
	Revision       int                    `gorm:"column:revision;not null"`
	Digest         string                 `gorm:"column:digest;not null"`
	State          string                 `gorm:"column:state;not null"`
	Deadline       time.Time              `gorm:"column:deadline;not null"`
	Events         json.RawMessage        `gorm:"column:events;type:jsonb;not null"`
	Conversation   *AssistantConversation `gorm:"belongsTo:1;foreignKey:Project,ConversationID;references:Project,ID;constraint:pilas_assistant_conversation_fk"`
}

// TableName 返回 pilas_assistant_turns 表名。
func (AssistantTurn) TableName() string {
	return "pilas_assistant_turns"
}
