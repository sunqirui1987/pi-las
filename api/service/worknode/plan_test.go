// 本文件验证逐条映射、三种视频场景参数及动作轨道约束，不连接存储或模型。
package worknode

import (
	"encoding/json"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// mappingSample 构造有两个机位和一项任务的固定公开索引。
func mappingSample(t *testing.T) dataset.PreviewSample {
	t.Helper()
	var sample dataset.PreviewSample
	err := json.Unmarshal([]byte(`{"episode":{"episode_index":7,"length":20,"fps":10,"tasks":["移动"],"cameras":[{"camera_key":"front","from_seconds":2,"to_seconds":4},{"camera_key":"side","from_seconds":4,"to_seconds":6}]}}`), &sample)
	if err != nil {
		t.Fatal(err)
	}
	return sample
}

// TestBuiltinEpisodePlan 检查每个发布实现可从同一条样本生成符合自身契约的输入。
func TestBuiltinEpisodePlan(t *testing.T) {
	sample := mappingSample(t)
	state := operatortask.ExecutionBinding{DefaultModel: "fixture"}
	for _, entry := range builtin.Tasks(nil, nil, nil) {
		def, err := entry.Definition.WithExampleModel(state.DefaultModel)
		if err != nil {
			t.Fatal(err)
		}
		step := Step{OperatorID: def.ID, Source: "episode", Output: "result"}
		node := Instance{ID: "fixture"}
		if def.InputType == "object" && !def.EpisodeVideo {
			// 结构化输入使用完整示例，不从当前片段猜测资产地址和标注。
			node.Bindings = map[string]InputBinding{"result": {Source: SourceLiteral, Text: string(def.ExampleInput)}}
		}
		if def.EpisodeVideo {
			node.Bindings = map[string]InputBinding{"result": {Source: "episode", Camera: "side"}}
		}
		compiled, call, err := compileStep(node, sample, step, nil, entry, state)
		if err != nil || compiled.Episode != 7 || !call.Matches(def, state.Revision) {
			t.Fatalf("%s 未能按契约生成步骤：%v", def.ID, err)
		}
		if !def.EpisodeVideo {
			continue
		}
		if call.Camera != "side" || call.Model != "fixture" || compiled.Execution != "" {
			t.Fatal("视频映射必须固定选中机位和默认模型，禁止复用")
		}
		switch def.ID {
		case "embodied_action_timeline":
			if !call.Context || !call.Mapping.ActionSegments {
				t.Fatal("动作算子应支持上下文和轨道写回")
			}
		case "embodied_object_recognition":
			if call.View != "fixed_camera" {
				t.Fatal("物品识别缺少默认视角")
			}
		case "embodied_sop_timeline":
			if len(call.Candidates) != 1 || call.Candidates[0] != "移动" {
				t.Fatal("候选步骤未读取当前 Episode 的任务")
			}
		}
		node.Bindings["result"] = InputBinding{Source: SourceLiteral, Text: "补充提示"}
		compiled, call, err = compileStep(node, sample, step, nil, entry, state)
		if err != nil {
			t.Fatalf("%s 应接收声明的补充提示：%v", def.ID, err)
		}
		payload, err := stepPayload(call, compiled.InputText)
		var params videoParameters
		if err != nil || json.Unmarshal(payload, &params) != nil {
			t.Fatal("视频参数必须是有效 JSON")
		}
		if call.Context && params.Context != "补充提示" || !call.Context && params.Query != "补充提示" {
			t.Fatal("视频提示没有绑定到声明的输入字段")
		}
		node.Bindings["result"] = InputBinding{Source: "episode", Camera: "missing"}
		if _, _, err := compileStep(node, sample, step, nil, entry, state); err == nil {
			t.Fatal("缺少指定机位时不得改用其他机位")
		}
	}
}

// TestEpisodeValues 验证不同 JSON 契约的默认值与结果类型，不为布尔值猜测业务含义。
func TestEpisodeValues(t *testing.T) {
	sample := mappingSample(t)
	for kind, want := range map[string]string{"number": "7", "integer": "7", "string": "7", "array": `["移动"]`, "null": "null"} {
		value, err := EpisodeInput(sample, operator.TaskDefinition{TaskInput: operator.TaskInput{InputType: kind}})
		if err != nil || value != want {
			t.Fatalf("%s 默认映射错误：%v", kind, err)
		}
	}
	if _, err := EpisodeInput(sample, operator.TaskDefinition{TaskInput: operator.TaskInput{InputType: "boolean"}}); err == nil {
		t.Fatal("布尔输入需要明确的绑定")
	}
	for raw, want := range map[string]string{`""`: "", "false": "false", "[]": "[]", "9007199254740993": "9007199254740993"} {
		value, err := stepOutput(operatortask.EpisodeCall{}, json.RawMessage(raw))
		if err != nil || value != want {
			t.Fatal("结果投影改变了空值、数组或精确数值")
		}
	}
	if _, err := stepOutput(operatortask.EpisodeCall{ResultField: "summary"}, json.RawMessage(`{"summary":null}`)); err == nil {
		t.Fatal("显式 null 不能替代已声明的 JSON 文本")
	}
}

// TestActionTrackProjection 验证区间写回时不会越界，后续空数组可明确清空轨道。
func TestActionTrackProjection(t *testing.T) {
	sample := mappingSample(t)
	if err := sample.ApplyActionSummary(`{"segments":[{"start":0,"end":1,"skill":"移动","description":"移动物品"}]}`); err != nil {
		t.Fatal(err)
	}
	if err := sample.ApplyActionSummary(`{"segments":[{"start":0,"end":3,"skill":"越界","description":"超时"}]}`); err == nil || len(sample.Episode.ActionSegments) != 1 {
		t.Fatal("失败映射不得改写原有分段")
	}
	if err := sample.ApplyActionSummary(`{"segments":[]}`); err != nil || len(sample.Episode.ActionSegments) != 0 {
		t.Fatal("空数组应清空结果轨道")
	}
}
