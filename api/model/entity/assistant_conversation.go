package entity

// AssistantConversation 按项目、工作流和用户隔离上游对话。
type AssistantConversation struct {
	Project            string    `gorm:"column:project;primaryKey"`
	ID                 string    `gorm:"column:id;primaryKey"`
	WorkflowID         string    `gorm:"column:workflow_id;not null"`
	UserID             string    `gorm:"column:user_id;not null"`
	Upstream           string    `gorm:"column:upstream;not null"`
	ConnectionRevision string    `gorm:"column:connection_revision;not null"`
	Sequence           int64     `gorm:"column:sequence;not null"`
	Closed             bool      `gorm:"column:closed;not null;default:false"`
	ActiveTurn         string    `gorm:"column:active_turn;not null"`
	Workflow           *Workflow `gorm:"belongsTo:1;foreignKey:Project,WorkflowID;references:Project,ID;constraint:pilas_assistant_workflow_fk"`
}

// TableName 返回 pilas_assistant_conversations 表名。
func (AssistantConversation) TableName() string {
	return "pilas_assistant_conversations"
}
