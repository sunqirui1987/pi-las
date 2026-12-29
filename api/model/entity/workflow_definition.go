// 本文件保存工作流程的当前修订及作者。
package entity

// WorkflowDefinition 保存共享流程的当前定义及运行快照指针，修订为零时只保留快照所需的引用。
type WorkflowDefinition struct {
	WorkspaceID string `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	ID          string `gorm:"column:id;type:text;primaryKey;not null"`
	Creator     string `gorm:"column:creator;type:text;not null"`
	Name        string `gorm:"column:name;type:text;not null"`
	Revision    int    `gorm:"column:revision;type:int;not null"`
	Latest      int    `gorm:"column:latest;type:int;not null"`
	Graph       []byte `gorm:"column:graph;type:jsonb;not null"`
}

// TableName 返回现行流程定义表名，与旧归档表区分。
func (WorkflowDefinition) TableName() string {
	return "pilas_workflow_definitions"
}
