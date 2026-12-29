// 本文件保存已完整结算的节点 Episode 产物，不保存命中的副本。
package entity

import "time"

// WorkflowNodeResult 是某次实际执行产生的不可变输出。
type WorkflowNodeResult struct {
	WorkspaceID string      `gorm:"column:workspace_id;type:text;primaryKey;not null;index:pilas_workflow_node_cache,priority:1"`
	ID          string      `gorm:"column:id;type:text;primaryKey;not null"`
	RunID       string      `gorm:"column:run_id;type:text;not null"`
	NodeID      string      `gorm:"column:node_id;type:text;not null;index:pilas_workflow_node_cache,priority:2"`
	Episode     int64       `gorm:"column:episode;type:bigint;not null;index:pilas_workflow_node_cache,priority:3"`
	Fingerprint string      `gorm:"column:fingerprint;type:text;not null;index:pilas_workflow_node_cache,priority:4"`
	Outputs     []byte      `gorm:"column:outputs;type:jsonb;not null"`
	CompletedAt time.Time   `gorm:"column:completed_at;type:timestamptz;not null;index:pilas_workflow_node_cache,priority:5,sort:desc"`
	Run         WorkflowRun `gorm:"foreignKey:WorkspaceID,RunID;references:WorkspaceID,ID;constraint:OnDelete:RESTRICT"`
}

// TableName 返回节点结果表名。
func (WorkflowNodeResult) TableName() string {
	return "pilas_workflow_node_results"
}
