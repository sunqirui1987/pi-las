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
		if def.Workflow == nil {
			continue
		}
		step := systemNode(def).Spec.Steps[0]
		selected := StepBinding{Key: "run"}
		if def.EpisodeVideo {
			selected.Bindings = []InputBinding{
				{Target: "/video", Source: "camera", Camera: "side"},
				{Target: "/query", Source: "literal", Value: []byte(`"补充提示"`)},
			}
		} else {
			// 共用独立实例中的字段值，逐项经过真实的目标校验，不绑定整份示例。
			template := def.Workflow.Templates[0]
			for _, candidate := range def.Workflow.Templates {
				if candidate.ID == "video_annotation" {
					template = candidate
				}
			}
			selected.Template = template.ID
			for _, field := range template.Inputs {
				if field.Source != "" {
					continue
				}
				value, err := selectJSON(string(def.ExampleInput), field.Path, "json")
				if err == nil {
					selected.Bindings = append(selected.Bindings, InputBinding{Target: field.Path, Source: "literal", Value: []byte(value)})
				}
			}
			if template.ID == "video_annotation" {
				selected.Bindings = []InputBinding{{Target: "/inputs/audit_rule", Source: "literal", Value: []byte(`"按规则审核"`)}}
			}
		}
		node := Instance{ID: "fixture", Steps: []StepBinding{selected}}
		compiled, call, err := compileStep(node, sample, step, nil, entry, state, nil, false)
		if err != nil || compiled.Episode != 7 || !call.Matches(def, state.Revision) {
			t.Fatalf("%s 生成步骤失败 %v", def.ID, err)
		}
		if !def.EpisodeVideo {
			continue
		}
		if call.Camera != "side" || compiled.Execution != "" {
			t.Fatal("未固定机位或错误复用")
		}
		raw, err := assemble(def.Workflow.Templates[0], call, compiled, nil, nil)
		var params struct {
			Model      string   `json:"model_name"`
			Query      string   `json:"query"`
			Candidates []string `json:"candidates"`
			View       string   `json:"view"`
		}
		if err != nil || json.Unmarshal(raw, &params) != nil || params.Model != "fixture" || params.Query != "补充提示" {
			t.Fatal("提示或模型错误")
		}
		if call.Mapping.WindowKind == "objects" && params.View != "fixed_camera" {
			t.Fatal("缺少视角")
		}
		if call.Mapping.WindowKind == "sop" && (len(params.Candidates) != 1 || params.Candidates[0] != "移动") {
			t.Fatal("候选错误")
		}
		node.Steps[0].Bindings[0].Camera = "missing"
		if _, _, err := compileStep(node, sample, step, nil, entry, state, nil, false); err == nil {
			t.Fatal("不能回退到其他机位")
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
