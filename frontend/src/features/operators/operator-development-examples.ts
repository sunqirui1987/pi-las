/** 仅供复制到 Go 项目的本地算子示例，不参与控制台运行或发布。 */

export const inputExample = `"  抓取   物体  "`;

export const outputExample = `"抓取 物体"`;

export const definitionCode = `// Package normalizetext 将一条文本中的连续空白合并为单个空格。
package normalizetext

import (
	_ "embed"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

//go:embed examples/input.json
var inputExample string

//go:embed examples/output.json
var outputExample string

// Definition 提供广场卡片、输入限制和同一次调用的示例。
func Definition() operator.TaskDefinition {
	return operator.TaskDefinition{
		Workflow: workflowSchema(),
		TaskSummary: operator.TaskSummary{
			ID:          "normalize_text",
			Name:        "文本规范化",
			Category:    "文本处理",
			Description: "去除首尾空白，将连续空白合并为一个空格。",
		},
		TaskInput: operator.TaskInput{
			InputType: "string",
			InputHint: "输入非空白字符串，原文最多 256 个字符。",
		},
		TaskOutput: operator.TaskOutput{
			OutputHint: "返回规范化后的字符串。",
		},
		ExamplePair: operator.ExamplePair{
			ExampleInput:  json.RawMessage(inputExample),
			ExampleOutput: json.RawMessage(outputExample),
		},
		TaskExecution: operator.TaskExecution{
			Dependency: operator.Dependency{
				ConfigRevision: "normalize-text-v1",
			},
		},
	}
}`;

export const inputCode = `// 本文件只解码和校验单条文本，不访问外部服务。
package normalizetext

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const maxTextRunes = 256

// parseText 拒绝非字符串、空白、空字符和超长输入。
func parseText(data json.RawMessage) (string, error) {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return "", domain.Problem("INVALID_INPUT", "data", "请输入字符串")
	}
	if strings.TrimSpace(text) == "" || strings.ContainsRune(text, 0) {
		return "", domain.Problem("INVALID_INPUT", "data", "请填写有效文本")
	}
	if utf8.RuneCountInString(text) > maxTextRunes {
		return "", domain.Problem("INVALID_INPUT", "data", "原文超过 256 个字符")
	}
	return text, nil
}`;

export const outputCode = `// 本文件将业务结果编码为 JSON 字符串。
package normalizetext

import (
	"encoding/json"
	"strings"
)

// normalizedOutput 合并空白并保留原有的词序和标点。
func normalizedOutput(text string) (json.RawMessage, error) {
	return json.Marshal(strings.Join(strings.Fields(text), " "))
}`;

export const taskCode = `// 本文件实现单次本地计算，任务受理和回执由平台负责。
package normalizetext

import (
	"context"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// Task 只处理调用方提供的一条文本。
type Task struct{}

// NewTask 构造无外部依赖的执行器。
func NewTask() *Task {
	return &Task{}
}

// ValidateInput 供网关离线检查示例和受理时校验输入。
func (*Task) ValidateInput(data json.RawMessage) error {
	_, err := parseText(data)
	return err
}

// Submit 直接返回结果，不创建上游任务。
func (*Task) Submit(_ context.Context, call operator.TaskCall) (operator.Submission, error) {
	text, err := parseText(call.Input)
	if err != nil {
		return operator.Submission{}, err
	}
	output, err := normalizedOutput(text)
	if err != nil {
		return operator.Submission{}, err
	}
	return operator.Submission{Output: output}, nil
}

// Poll 拒绝对本地同步结果发起上游查询。
func (*Task) Poll(context.Context, operator.PollCall) (operator.PollResult, error) {
	return operator.PollResult{}, domain.Problem("OPERATOR_FAILED", "", "本地算子没有上游任务")
}`;

export const testCode = `// 本文件离线核对公开示例、输入边界和同步结果。
package normalizetext

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// TestNormalizeText 确保示例可运行，拒绝无效数据和上游续查。
func TestNormalizeText(t *testing.T) {
	task := NewTask()
	def := Definition()
	if err := task.ValidateInput(def.ExampleInput); err != nil {
		t.Fatal(err)
	}
	result, err := task.Submit(t.Context(), operator.TaskCall{Input: def.ExampleInput})
	if err != nil {
		t.Fatal(err)
	}
	if result.UpstreamID != "" || !bytes.Equal(result.Output, bytes.TrimSpace(def.ExampleOutput)) {
		t.Fatal("结果与公开示例不符")
	}
	for _, raw := range []string{\`null\`, \`42\`, \`"   "\`, \`"\\u0000"\`} {
		if task.ValidateInput(json.RawMessage(raw)) == nil {
			t.Fatal("应拒绝无效输入")
		}
	}
	for _, size := range []int{256, 257} {
		data, err := json.Marshal(strings.Repeat("字", size))
		if err != nil {
			t.Fatal(err)
		}
		if (task.ValidateInput(data) == nil) != (size == 256) {
			t.Fatalf("长度边界错误，字符数为 %d", size)
		}
	}
	if _, err := task.Poll(t.Context(), operator.PollCall{}); err == nil {
		t.Fatal("本地算子应拒绝续查")
	}
}`;

export const releaseCode = `{
	define: normalizetext.Definition,
	build: func() operator.TaskExecutor {
		return normalizetext.NewTask()
	},
},`;

/** 由文本算子在自己的包内声明工作流能力和版本。 */
export const schemaCode = `// 本文件定义文本规范化在工作流中的可选来源与结果类型。
package normalizetext

import "github.com/sunqirui1987/pi-las/api/service/operator"

// workflowSchema 要求成员为每个实例选择一条文本来源。
func workflowSchema() *operator.WorkflowSchema {
	return &operator.WorkflowSchema{
		Version: 1,
		Templates: []operator.WorkflowTemplate{{
			ID:   "run",
			Name: "规范化文本",
			Inputs: []operator.Field{{
				Label:    "原文",
				Type:     "string",
				Required: true,
				Min:      1,
				Max:      256,
			}},
			Outputs: []operator.Field{{
				Label: "规范化结果",
				Type:  "string",
			}},
		}},
	}
}`;
