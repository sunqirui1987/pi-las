// 验证绑定输入、路径精度和录制隔离，不发起外部请求。
package binding

import (
	"encoding/json"
	"testing"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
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
		`{"target":"/a","source":"upstream","node_id":"motion","output":"actions","path":"/segments"}`,
	} {
		var binding Input
		if err := json.Unmarshal([]byte(raw), &binding); err != nil || !binding.Valid() {
			t.Fatalf("拒绝合法来源 %s %v", raw, err)
		}
	}
	for _, raw := range []string{
		`{"target":"/a","source":"previous","step_key":"first","output":"item"}`,
		`{"target":"/a","source":"parameter","parameter":"label"}`,
		`{"source":"literal","value":1}`,
		`{"target":"","target":"","source":"literal","value":"x"}`,
		`{"target":"","source":"episode","value":"x"}`,
		`{"target":"","source":"other"}`,
		`{"target":"/video","source":"camera","camera":"front","first_available":true}`,
		`{"target":"","source":"previous","step_key":"future","output":"item"}`,
	} {
		var binding Input
		if json.Unmarshal([]byte(raw), &binding) == nil && binding.Valid() {
			t.Fatal("错误来源被接受", raw)
		}
	}
}

// TestBoundStepIsolation 即使位置合法，也不得借用其他运行、Episode 或未完成步骤。
func TestBoundStepIsolation(t *testing.T) {
	step := entity.WorkflowRunStep{WorkspaceID: "workspace", RunID: "run", Episode: 7, Position: 2}
	input := operatortask.BoundField{Position: 1, Identity: "motion/actions", Path: "/segments"}
	prior := step
	prior.Position = 1
	prior.Status = "COMPLETED"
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
			bad.Status = "RUNNING"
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

// TestRejectInvalidPredecessor 拒绝跨条、未完成、无效位置和损坏的上游结果，派发前即停止。
func TestRejectInvalidPredecessor(t *testing.T) {
	binding := operatortask.BoundField{Position: 1, Identity: "a/result"}
	step := entity.WorkflowRunStep{Position: 2, Episode: 7}
	calls := map[int]operatortask.EpisodeCall{
		1: {Mapping: operator.EpisodeMapping{WindowKind: "actions"}},
		2: {WindowEnd: 8, Kind: "video"},
	}
	for _, prior := range []entity.WorkflowRunStep{
		{Episode: 8, Status: "COMPLETED"},
		{Episode: 7, Status: "PENDING"},
		{Position: 1, Episode: 7, Status: "COMPLETED", OutputText: "invalid"},
	} {
		if _, err := DependencyValue(binding, calls[2], step, []entity.WorkflowRunStep{prior}, calls); err == nil {
			t.Error("上游状态未拦截")
		}
	}
	binding.Position = 2
	if _, err := DependencyValue(binding, calls[2], step, nil, calls); err == nil {
		t.Error("允许引用自身")
	}
}

// TestSelectJSON 保证同条嵌套字段选择不损失精度或允许未声明的脚本。
func TestSelectJSON(t *testing.T) {
	const source = `{"a/b":[{"~value":12345678901234567890,"name":"拾取"}]}`
	value, err := SelectJSON(source, "/a~1b/0/~0value", "json")
	if err != nil || value != "12345678901234567890" {
		t.Fatal("整数精度丢失")
	}
	value, err = SelectJSON(source, "/a~1b/0/name", TextType)
	if err != nil || value != "拾取" {
		t.Fatal("未读取字符串")
	}
	for _, path := range []string{"bad", "/~3", "/a~1b/01", "/a~1b/0/missing"} {
		if _, err := SelectJSON(source, path, TextType); err == nil {
			t.Fatalf("错误路径未拒绝 %s", path)
		}
	}
}

// TestEpisodeProjection 只取声明的字段，缺失必填项不能生成样本，字段选择不能跨越值类型。
func TestEpisodeProjection(t *testing.T) {
	var sample dataset.PreviewSample
	sample.Episode.Index = 7
	sample.Episode.Tasks = []string{"移动"}
	sample.Episode.Tasks = nil
	def := operator.TaskDefinition{TaskInput: operator.TaskInput{InputType: "array"}}
	if text, err := EpisodeInput(sample, def); err != nil || text != "[]" {
		t.Error("空任务数组错误")
	}
	def.InputType = "object"
	def.Parameters = []operator.Parameter{{Name: "episode_index", Required: true}}
	if text, err := EpisodeInput(sample, def); err != nil || text != `{"episode_index":7}` {
		t.Error("投影包含其他字段")
	}
	def.Parameters[0].Name = "missing"
	if _, err := EpisodeInput(sample, def); err == nil {
		t.Error("没有校验必填字段")
	}
	if raw, err := selectedValue(`{"tasks":["抓取"]}`, "object", "/tasks/0"); err != nil || string(raw) != `"抓取"` {
		t.Fatal("无法选取任务")
	}
	for _, bad := range []string{"", "{", "{}", `{"tasks":42}`, `{"tasks":[]}`} {
		if _, err := selectedValue(bad, "object", "/tasks/0"); err == nil {
			t.Error("接受无效来源", bad)
		}
	}
}

// TestEpisodeValues 验证不同 JSON 契约的默认值与结果类型，不为布尔值猜测业务含义。
func TestEpisodeValues(t *testing.T) {
	var sample dataset.PreviewSample
	sample.Episode.Index = 7
	sample.Episode.Tasks = []string{"移动"}
	for kind, want := range map[string]string{"number": "7", "integer": "7", "string": "7", "array": `["移动"]`, "null": "null"} {
		value, err := EpisodeInput(sample, operator.TaskDefinition{TaskInput: operator.TaskInput{InputType: kind}})
		if err != nil || value != want {
			t.Fatalf("%s 默认映射错误：%v", kind, err)
		}
	}
	if _, err := EpisodeInput(sample, operator.TaskDefinition{TaskInput: operator.TaskInput{InputType: "boolean"}}); err == nil {
		t.Fatal("布尔输入需要明确的绑定")
	}
}

// TestDefaultVideoModel 拒绝将误填的邮箱绑定到执行输入，手动选择的模型保持原值。
func TestDefaultVideoModel(t *testing.T) {
	state := operatortask.ExecutionBinding{DefaultModel: "member@example.test"}
	field := Input{Source: "default_model", Target: "/model_name"}
	if _, err := StaticValue(dataset.PreviewSample{}, operator.TaskDefinition{}, state, field); err == nil {
		t.Fatal("默认视频模型不应接受邮箱")
	}
	field.Source = SourceLiteral
	field.Value = []byte(`"vendor/model"`)
	raw, err := StaticValue(dataset.PreviewSample{}, operator.TaskDefinition{}, state, field)
	if err != nil || string(raw) != string(field.Value) {
		t.Fatal("显式模型不应被默认设置覆盖")
	}
}
