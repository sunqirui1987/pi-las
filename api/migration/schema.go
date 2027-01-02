// 本文件按外键依赖顺序注册当前工作台实体。
package migration

import "github.com/sunqirui1987/pi-las/api/model/entity"

// schemaModels 是迁移与启动检查共用的结构来源，不包含数据库版本表。
func schemaModels() []any {
	return []any{
		&entity.User{},
		&entity.AuthKey{},
		&entity.Capture{},
		&entity.CapturePart{},
		&entity.CaptureFile{},
		&entity.ClientToken{},
		&entity.KodoConnection{},
		&entity.ModelConnection{},
		&entity.LASConnection{},
		&entity.OperatorRegistration{},
		&entity.Recording{},
		&entity.ConversionTask{},
		&entity.DatasetFile{},
		&entity.Dataset{},
		&entity.OperatorTask{},
		&entity.DepthPreview{},
		&entity.Receipt{},
		&entity.WorkNode{},
		&entity.WorkNodeVersion{},
		&entity.WorkflowDefinition{},
		&entity.WorkflowRelease{},
		&entity.WorkflowRun{},
		&entity.WorkflowNodeResult{},
		&entity.WorkflowRunStep{},
		&entity.DatasetVersion{},
		&entity.DatasetLabelRevision{},
		&entity.WorkflowRunInput{},
		&entity.DatasetVersionSource{},
		&entity.DatasetBatch{},
		&entity.DatasetPartition{},
		&entity.TrainingPlan{},
	}
}
