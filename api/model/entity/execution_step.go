// 本文件保存节点顺序、调用配置与节点阶段产物。
package entity

import "encoding/json"

// ExecutionStep 记录外发边界和阶段产物；配置与阶段清单均不透传。
type ExecutionStep struct {
	WorkspaceID     string          `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	RunID           string          `gorm:"column:run_id;type:text;primaryKey;not null"`
	Position        int             `gorm:"column:position;type:integer;primaryKey;autoIncrement:false;not null;check:pilas_execution_position,position >= 0"`
	NodeID          string          `gorm:"column:node_id;type:text;not null"`
	OperatorID      string          `gorm:"column:operator_id;type:text;not null"`
	Version         string          `gorm:"column:version;type:text;not null"`
	Status          string          `gorm:"column:status;type:text;not null;check:pilas_execution_step_status,status IN ('QUEUED', 'RUNNING', 'SUCCEEDED', 'FAILED', 'SKIPPED')"`
	RequestID       string          `gorm:"column:request_id;type:text;not null"`
	Config          json.RawMessage `gorm:"column:config;type:jsonb;not null"`
	DispatchStarted bool            `gorm:"column:dispatch_started;type:boolean;not null;default:false"`
	Stage           json.RawMessage `gorm:"column:stage;type:jsonb"`
	Run             *ExecutionRun   `gorm:"belongsTo:1;foreignKey:WorkspaceID,RunID;references:WorkspaceID,ID;constraint:pilas_execution_step_fk,OnDelete:RESTRICT"`
}

// TableName 返回正式运行节点的表名。
func (ExecutionStep) TableName() string {
	return "pilas_execution_steps"
}
