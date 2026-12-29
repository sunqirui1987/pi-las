// 本文件处理任务执行依赖和控制台的示例预填。
package operatortask

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// TaskDetail 合并公开定义与在线测试需要的状态，不公开连接修订或凭证。
type TaskDetail struct {
	operator.TaskDefinition
	ExampleModelField string `json:"example_model_field,omitempty"`
}

// ExecutionBinding 固定实际执行连接及其默认模型。
type ExecutionBinding struct {
	Revision     string
	DefaultModel string
}

// BindingStore 只读取工作台连接修订和非敏感的模型默认值。
type BindingStore interface {
	// Binding 未配置依赖时返回空修订，数据库故障返回错误。
	Binding(context.Context, string, operator.Dependency) (ExecutionBinding, error)
}

// executionBinding 在提交、派发和恢复时检查实际依赖，各种入口使用同一规则。
func (s *TaskService) executionBinding(ctx context.Context, workspace string, dependency operator.Dependency) (ExecutionBinding, error) {
	binding, err := s.bindings.Binding(ctx, workspace, dependency)
	if err != nil {
		return ExecutionBinding{}, err
	}
	if dependency.Connection != "" && binding.Revision == "" {
		if dependency.Connection != operator.ModelConnection {
			return binding, logging.Diagnose(domain.Problem("NO_ALLOWED_ROUTE", "las_connection", "请管理员在平台管理中配置火山数据湖 LAS_DEFAULT_API_KEY。"), logging.Failure{
				Component: "las", Operation: "resolve_binding", Reason: "las_connection_missing",
			})
		}
		return binding, logging.Diagnose(domain.Problem("NO_ALLOWED_ROUTE", "model_name", "未配置模型连接。"), logging.Failure{
			Component: "operator", Operation: "resolve_binding", Reason: "model_connection_missing",
		})
	}
	return binding, nil
}

// Describe 使用公开契约构造独立的示例副本。没有模型字段的算子无需查询连接。
func (s *TaskService) Describe(ctx context.Context, workspace, id string) (TaskDetail, error) {
	definition, err := s.catalog.Describe(ctx, workspace, id)
	if err != nil {
		return TaskDetail{}, err
	}
	item := TaskDetail{TaskDefinition: definition}
	if definition.ModelField == "" {
		return item, nil
	}
	state, err := s.bindings.Binding(ctx, workspace, definition.Dependency)
	if err != nil {
		return TaskDetail{}, err
	}
	if state.DefaultModel == "" {
		item.ExampleModelField = definition.ModelField
		return item, nil
	}
	item.TaskDefinition, err = definition.WithExampleModel(state.DefaultModel)
	if err != nil {
		return TaskDetail{}, err
	}
	return item, nil
}
