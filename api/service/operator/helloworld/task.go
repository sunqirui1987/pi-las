// Package helloworld 提供不依赖模型的本地问候算子。
package helloworld

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// ExecutionRevision 随本地问候的实际执行语义变化，用于节点结果复用。
const ExecutionRevision = "hello-v1"

// Task 是无外部依赖的问候算子。
type Task struct{}

// NewTask 构造本地问候算子。
func NewTask() *Task {
	return &Task{}
}

// Definition 声明字符串输入和单元素数组输出。
func Definition() operator.TaskDefinition {
	return operator.TaskDefinition{
		TaskSummary: operator.TaskSummary{ID: "hello_world", Name: "Hello World", Category: "测试工具", Icon: "terminal", Description: "接收一个名字，返回一条问候。"},
		InputType:   "string",
		EpisodeMapping: operator.EpisodeMapping{
			Output:     "greeting",
			SingleText: true,
			Reusable:   true,
		},
		Dependency:    operator.Dependency{ConfigRevision: ExecutionRevision},
		InputHint:     "接收问候的名字，长度为 1 至 80 个字符。",
		Example:       json.RawMessage(`"机器人"`),
		ExampleOutput: json.RawMessage(`["Hello, 机器人!"]`),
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
func (*Task) Poll(context.Context, string) (operator.PollResult, error) {
	return operator.PollResult{}, domain.Problem("OPERATOR_FAILED", "", "本地算子没有上游任务")
}
