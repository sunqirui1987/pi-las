// 本文件验证绑定声明、同条访问和共享投影的边界，不调用外部服务。
package worknode

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// TestBindingSources 来源专属字段不能混用，显式 null、空值和根目标必须保留。
func TestBindingSources(t *testing.T) {
	for _, raw := range []string{
		`{"target":"","source":"literal","value":null}`,
		`{"target":"","source":"episode","path":"/tasks/0"}`,
		`{"target":"/video","source":"camera","first_available":true}`,
		`{"target":"/model_name","source":"default_model"}`,
		`{"target":"/a","source":"annotation","annotation_id":"example"}`,
		`{"target":"/a","source":"previous","step_key":"first","output":"item"}`,
		`{"target":"/a","source":"upstream","node_id":"motion","output":"actions","path":"/segments"}`,
		`{"target":"/a","source":"parameter","parameter":"label"}`,
	} {
		var binding InputBinding
		if err := json.Unmarshal([]byte(raw), &binding); err != nil || !binding.Valid([]string{"label"}, map[string]string{"first": "item"}) {
			t.Fatalf("拒绝合法来源 %s %v", raw, err)
		}
	}
	for _, raw := range []string{
		`{"source":"literal","value":1}`,
		`{"target":"","target":"","source":"literal","value":"x"}`,
		`{"target":"","source":"episode","value":"x"}`,
		`{"target":"","source":"other"}`,
		`{"target":"/video","source":"camera","camera":"front","first_available":true}`,
		`{"target":"","source":"previous","step_key":"future","output":"item"}`,
	} {
		var binding InputBinding
		if json.Unmarshal([]byte(raw), &binding) == nil && binding.Valid(nil, nil) {
			t.Fatal("错误来源被接受", raw)
		}
	}
}

// TestProjectionLimits 以字节计算上限，验证字符串不会被重新解析为对象。
func TestProjectionLimits(t *testing.T) {
	template := operator.WorkflowTemplate{Outputs: []operator.Field{{Type: "string"}}}
	for _, size := range []int{65536, 65537} {
		data := json.RawMessage(`"` + strings.Repeat("a", size) + `"`)
		text, err := projectOutput(template, operatortask.EpisodeCall{}, data)
		if size == 65536 && (err != nil || len(text) != size) || size == 65537 && err == nil {
			t.Fatal("共享标注字节边界不正确", size)
		}
	}
	template.Outputs[0].Type = "object"
	if _, err := projectOutput(template, operatortask.EpisodeCall{}, json.RawMessage(`"{}"`)); err == nil {
		t.Fatal("接受了内容为 JSON 的纯文本")
	}
}

// TestBoundStepIsolation 即使位置合法，也不得借用其他运行、Episode 或未完成步骤。
func TestBoundStepIsolation(t *testing.T) {
	step := entity.WorkflowRunStep{WorkspaceID: "workspace", RunID: "run", Episode: 7, Position: 2}
	input := operatortask.BoundField{Position: 1, Identity: "motion/actions", Path: "/segments"}
	prior := step
	prior.Position = 1
	prior.Status = stepCompleted
	prior.NodeID = "motion"
	prior.OutputField = "actions"
	prior.OutputText = `{"segments":[]}`
	calls := map[int]operatortask.EpisodeCall{1: {Output: operator.Field{Type: "object"}}}
	// read 通过执行和缓存共用的选择逻辑检查一个前置步骤。
	read := func(source entity.WorkflowRunStep) (json.RawMessage, error) {
		return DependencyValue(input, operatortask.EpisodeCall{}, step, []entity.WorkflowRunStep{source}, calls)
	}
	if raw, err := read(prior); err != nil || string(raw) != "[]" {
		t.Fatal("本条分段未正确选取")
	}
	for i := 0; i < 5; i++ {
		bad := prior
		switch i {
		case 0:
			bad.RunID = "other"
		case 1:
			bad.Episode++
		case 2:
			bad.Status = stepRunning
		case 3:
			bad.WorkspaceID = "other"
		case 4:
			bad.NodeID = "other"
		}
		if _, err := read(bad); err == nil {
			t.Error("允许读取越界结果", i)
		}
	}
}

// TestStandaloneIsNotNode 只声明独立调用的算子不应自动出现在工作节点目录。
func TestStandaloneIsNotNode(t *testing.T) {
	def := builtin.Tasks(nil, nil, nil)[0].Definition
	def.Workflow = nil
	service, err := NewService(nil, []operator.TaskDefinition{def})
	if err != nil || len(service.choices) != 0 {
		t.Fatal("未声明模板时生成了工作节点")
	}
}
