// 本文件提供运行资格及控制台的输入示例。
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
	Availability      string `json:"availability"`
	ExampleModelField string `json:"example_model_field,omitempty"`
}

// ExecutionBinding 固定实际执行连接，不授予独立调用资格。
type ExecutionBinding struct {
	Revision     string
	DefaultModel string
}

// VerificationState 为独立调用附加该连接下的在线测试结果。
type VerificationState struct {
	ExecutionBinding
	Available bool
}

// VerificationStore 按工作台、算子 ID 和依赖维护测试通过记录。
type VerificationStore interface {
	// Binding 只读取当前工作台已配置的执行依赖。
	Binding(context.Context, string, operator.Dependency) (ExecutionBinding, error)
	// State 返回当前连接修订、示例模型和执行资格。
	State(context.Context, string, string, operator.Dependency) (VerificationState, error)
	// CompleteTest 在成功结算事务中记录当次通过验证的依赖。
	CompleteTest(context.Context, string, string, string, string) error
}

// executionBinding 分开检查独立入口的测试资格与工作节点的执行依赖。
func (s *TaskService) executionBinding(ctx context.Context, purpose Purpose, workspace, id string, dependency operator.Dependency) (ExecutionBinding, error) {
	var binding ExecutionBinding
	switch purpose {
	case WorkflowTask, TestTask:
		current, err := s.verification.Binding(ctx, workspace, dependency)
		if err != nil {
			return binding, err
		}
		binding = current
	case ClientTask, ConsoleTask:
		state, err := s.verification.State(ctx, workspace, id, dependency)
		if err != nil {
			return binding, err
		}
		if !state.Available && (!dependency.RequiresModelConnection || state.Revision != "") {
			return binding, domain.Problem("NO_ALLOWED_ROUTE", "operator_id", "此算子尚未通过验证。")
		}
		binding = state.ExecutionBinding
	default:
		return binding, domain.Problem("FORBIDDEN", "", "未知的算子调用用途")
	}
	if dependency.RequiresModelConnection && binding.Revision == "" {
		return binding, logging.Diagnose(domain.Problem("NO_ALLOWED_ROUTE", "model_name", "未配置模型连接。"), logging.Failure{
			Component: "operator", Operation: "resolve_binding", Reason: "model_connection_missing",
		})
	}
	return binding, nil
}

// Describe 提供参数说明、可编辑示例和当前普通运行资格。
func (s *TaskService) Describe(ctx context.Context, workspace, id string) (TaskDetail, error) {
	definition, err := s.catalog.Describe(ctx, workspace, id)
	if err != nil {
		return TaskDetail{}, err
	}
	state, err := s.verification.State(ctx, workspace, id, definition.Dependency)
	if err != nil {
		return TaskDetail{}, err
	}
	item := TaskDetail{TaskDefinition: definition, Availability: "UNAVAILABLE"}
	if state.Available {
		item.Availability = "AVAILABLE"
	}
	if field := definition.ModelField; field != "" {
		if state.DefaultModel == "" {
			item.ExampleModelField = field
		} else {
			item.Example, err = definition.ExampleWithModel(state.DefaultModel)
			if err != nil {
				return TaskDetail{}, err
			}
		}
	}
	return item, nil
}
