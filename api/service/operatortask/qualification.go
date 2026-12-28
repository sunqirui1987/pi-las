// 本文件提供运行资格及控制台的输入示例。
package operatortask

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// TaskDetail 合并公开定义与在线测试需要的状态，不公开连接修订或凭证。
type TaskDetail struct {
	operator.TaskDefinition
	Availability      string `json:"availability"`
	ExampleModelField string `json:"example_model_field,omitempty"`
}

// VerificationState 将资格和同一次读取的连接信息关联起来。
type VerificationState struct {
	Revision     string
	Available    bool
	DefaultModel string
}

// VerificationStore 按工作台、算子 ID 和依赖维护测试通过记录。
type VerificationStore interface {
	// State 返回当前连接修订、示例模型和执行资格。
	State(context.Context, string, string, operator.Dependency) (VerificationState, error)
	// CompleteTest 在成功结算事务中记录当次通过验证的依赖。
	CompleteTest(context.Context, string, string, string, string) error
}

// Available 检查已登记算子在当前依赖下是否允许执行。
func (s *TaskService) Available(ctx context.Context, workspace, id string) (bool, error) {
	definition, err := s.catalog.Describe(ctx, workspace, id)
	if err != nil {
		return false, err
	}
	state, err := s.verification.State(ctx, workspace, id, definition.Dependency)
	return state.Available, err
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
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(definition.Example, &fields); err != nil || fields == nil {
				return TaskDetail{}, fmt.Errorf("算子 %s 的模型示例必须为 JSON 对象", id)
			}
			// 字符串始终可编码；每次生成新对象，不改共享定义或保存的连接。
			fields[field], _ = json.Marshal(state.DefaultModel)
			item.Example, err = json.Marshal(fields)
			if err != nil {
				return TaskDetail{}, fmt.Errorf("算子 %s 的示例无法编码", id)
			}
		}
	}
	return item, nil
}
