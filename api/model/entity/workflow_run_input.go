// 本文件按运行与画布实例保存额外输入，用于回执查询和重放。
package entity

// WorkflowRunInput 保存受理时的登记编号，删除源登记不删除历史回执。
type WorkflowRunInput struct {
	WorkspaceID string      `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	RunID       string      `gorm:"column:run_id;type:text;primaryKey;not null"`
	NodeID      string      `gorm:"column:node_id;type:text;primaryKey;not null"`
	DatasetID   string      `gorm:"column:dataset_id;type:text;not null"`
	Run         WorkflowRun `gorm:"foreignKey:WorkspaceID,RunID;references:WorkspaceID,ID;constraint:OnDelete:CASCADE"`
}

// TableName 返回画布额外输入表。
func (WorkflowRunInput) TableName() string {
	return "pilas_workflow_run_inputs"
}
