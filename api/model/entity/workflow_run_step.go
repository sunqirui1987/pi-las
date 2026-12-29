// 本文件记录每个 Episode 的执行步骤与算子任务检查点。
package entity

// WorkflowRunStep 保存单步输入映射、任务引用和已确认结果。
type WorkflowRunStep struct {
	WorkspaceID   string              `gorm:"column:workspace_id;type:text;primaryKey;not null;uniqueIndex:pilas_workflow_step_task,priority:1"`
	RunID         string              `gorm:"column:run_id;type:text;primaryKey;not null"`
	Position      int                 `gorm:"column:position;type:int;primaryKey;autoIncrement:false;not null"`
	Episode       int64               `gorm:"column:episode;type:bigint;not null"`
	NodeID        string              `gorm:"column:node_id;type:text;not null"`
	NodeName      string              `gorm:"column:node_name;type:text;not null"`
	OperatorID    string              `gorm:"column:operator_id;type:text;not null"`
	InputText     string              `gorm:"column:input_text;type:text;not null"`
	InputSource   string              `gorm:"column:input_source;type:text;not null"`
	InputField    string              `gorm:"column:input_field;type:text;not null"`
	RecipeID      string              `gorm:"column:recipe_id;type:text;not null"`
	RecipeVersion int                 `gorm:"column:recipe_version;type:int;not null"`
	Execution     string              `gorm:"column:execution;type:text;not null"`
	ArtifactID    *string             `gorm:"column:artifact_id;type:text"`
	Artifact      *WorkflowNodeResult `gorm:"foreignKey:WorkspaceID,ArtifactID;references:WorkspaceID,ID;constraint:OnDelete:RESTRICT"`
	Previous      int                 `gorm:"column:previous;type:int;not null"`
	OutputField   string              `gorm:"column:output_field;type:text;not null"`
	TaskID        *string             `gorm:"column:task_id;type:text;uniqueIndex:pilas_workflow_step_task,priority:2"`
	Status        string              `gorm:"column:status;type:text;not null;check:pilas_workflow_step_status,status IN ('PENDING','RUNNING','COMPLETED','FAILED')"`
	Code          string              `gorm:"column:code;type:text;not null"`
	OutputText    string              `gorm:"column:output_text;type:text;not null"`
	Run           WorkflowRun         `gorm:"foreignKey:WorkspaceID,RunID;references:WorkspaceID,ID;constraint:OnDelete:CASCADE"`
	Task          *OperatorTask       `gorm:"foreignKey:WorkspaceID,TaskID;references:WorkspaceID,ID;constraint:OnDelete:RESTRICT"`
}

// TableName 返回运行步骤表名。
func (WorkflowRunStep) TableName() string { return "pilas_workflow_run_steps" }
