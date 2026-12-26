// 本文件按外键依赖顺序注册当前工作台实体。
package migration

import "github.com/sunqirui1987/pi-las/api/model/entity"

// schemaModels 是迁移与启动检查共用的结构来源，不包含数据库版本表。
func schemaModels() []any {
	return []any{
		&entity.User{},
		&entity.Invitation{},
		&entity.ProjectToken{},
		&entity.KodoConnection{},
		&entity.Workflow{},
		&entity.WorkflowVersion{},
		&entity.AssistantConversation{},
		&entity.AssistantSettings{},
		&entity.AssistantTurn{},
		&entity.AssistantCandidate{},
		&entity.Dataset{},
		&entity.Release{},
		&entity.Snapshot{},
		&entity.OperatorVersion{},
		&entity.OperatorConfig{},
		&entity.ModelTestRun{},
		&entity.AgentRegistration{},
		&entity.ExecutionRun{},
		&entity.ExecutionStep{},
		&entity.Receipt{},
	}
}
