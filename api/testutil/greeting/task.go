// Package greeting 为路由和工作节点测试提供可复用的本地任务，不进入发布清单。
package greeting

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// ID 仅登记在临时测试 schema 内。
const ID = "fixture_greeting"

// Task 是无外部依赖的问候算子。
type Task struct{}

// NewTask 构造本地问候算子。
func NewTask() *Task {
	return &Task{}
}

// Definition 声明字符串输入和单元素数组输出。
func Definition() operator.TaskDefinition {
	return operator.TaskDefinition{
		Workflow: &operator.WorkflowSchema{
			Version: 1,
			Templates: []operator.WorkflowTemplate{{
				ID:   "run",
				Name: "逐条执行",
				Inputs: []operator.Field{{
					Type:     "string",
					Label:    "输入",
					Source:   "episode",
					Required: true,
				}},
				Outputs: []operator.Field{{Type: "string", Label: "结果"}},
			}},
		},
		TaskSummary: operator.TaskSummary{
			ID:       ID,
			Name:     "本地问候夹具",
			Category: "测试",
		},
		TaskInput: operator.TaskInput{
			InputType: "string",
		},
		ExamplePair: operator.ExamplePair{
			ExampleInput:  json.RawMessage(`"机器人"`),
			ExampleOutput: json.RawMessage(`["Hello, 机器人!"]`),
		},
		TaskExecution: operator.TaskExecution{
			Dependency: operator.Dependency{ConfigRevision: "fixture-v1"},
			EpisodeMapping: operator.EpisodeMapping{
				Output:     "greeting",
				SingleText: true,
				Reusable:   true,
			},
		},
	}
}

// ValidateInput 限制问候对象为非空字符串，最多 80 个字符。
func (*Task) ValidateInput(payload json.RawMessage) error {
	var name string
	if err := json.Unmarshal(payload, &name); err != nil || strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 80 {
		return domain.Problem("INVALID_INPUT", "data", "请填写 1 至 80 字符的名字")
	}
	return nil
}

// Submit 立即返回问候数组，不需要上游任务编号。
func (*Task) Submit(_ context.Context, call operator.TaskCall) (operator.Submission, error) {
	var name string
	if err := json.Unmarshal(call.Input, &name); err != nil {
		return operator.Submission{}, err
	}
	output, err := json.Marshal([]string{"Hello, " + name + "!"})
	return operator.Submission{Output: output}, err
}

// Poll 本地提交已完成，平台不会为此算子安排上游查询。
func (*Task) Poll(context.Context, operator.PollCall) (operator.PollResult, error) {
	return operator.PollResult{}, domain.Problem("OPERATOR_FAILED", "", "本地算子没有上游任务")
}
