// 本文件处理任务执行依赖和控制台的示例预填。
package operatortask

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// CatalogCard 只提供缺失的连接类型，不将管理端配置交给浏览器。
type CatalogCard struct {
	SupportsWorkflow bool `json:"supports_workflow"`
	operator.TaskSummary
	MissingConnection operator.ConnectionKind `json:"missing_connection,omitempty"`
}

// TaskDetail 合并公开定义与在线测试需要的状态，不公开连接修订或凭证。
type TaskDetail struct {
	operator.TaskDefinition
	MissingConnection operator.ConnectionKind `json:"missing_connection,omitempty"`
	ExampleModelField string                  `json:"example_model_field,omitempty"`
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

// missingConnection 与执行依赖使用同一修订判断。未指定默认模型时仍可手填模型。
func (b ExecutionBinding) missingConnection(kind operator.ConnectionKind) operator.ConnectionKind {
	if b.Revision == "" {
		return kind
	}
	return ""
}

// ListCards 在一次目录请求内按连接类型复用解析结果，读取失败时不能误报为未配置。
func (s *TaskService) ListCards(ctx context.Context, workspace, query, category string) ([]CatalogCard, error) {
	items, err := s.catalog.ListTasks(ctx, workspace, query, category)
	if err != nil {
		return nil, err
	}
	missing := make(map[operator.ConnectionKind]operator.ConnectionKind)
	cards := make([]CatalogCard, 0, len(items))
	for _, item := range items {
		kind := item.Dependency.Connection
		if _, known := missing[kind]; !known && kind != "" {
			binding, err := s.bindings.Binding(ctx, workspace, item.Dependency)
			if err != nil {
				return nil, err
			}
			missing[kind] = binding.missingConnection(kind)
		}
		cards = append(cards, CatalogCard{
			TaskSummary:       item.TaskSummary,
			SupportsWorkflow:  item.SupportsWorkflow,
			MissingConnection: missing[kind],
		})
	}
	return cards, nil
}

// Describe 从同一份连接状态生成配置提示和示例副本，保留未配置时的文档访问。
func (s *TaskService) Describe(ctx context.Context, workspace, id string) (TaskDetail, error) {
	definition, err := s.catalog.Describe(ctx, workspace, id)
	if err != nil {
		return TaskDetail{}, err
	}
	item := TaskDetail{TaskDefinition: definition}
	if definition.Dependency.Connection == "" {
		return item, nil
	}
	state, err := s.bindings.Binding(ctx, workspace, definition.Dependency)
	if err != nil {
		return TaskDetail{}, err
	}
	item.MissingConnection = state.missingConnection(definition.Dependency.Connection)
	if definition.ModelField == "" {
		return item, nil
	}
	if !operator.ValidModelName(state.DefaultModel) {
		item.ExampleModelField = definition.ModelField
		return item, nil
	}
	item.TaskDefinition, err = definition.WithExampleModel(state.DefaultModel)
	if err != nil {
		return TaskDetail{}, err
	}
	return item, nil
}
