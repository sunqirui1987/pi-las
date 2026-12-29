// 本文件检查视频窗口上下文和 Episode 输入隔离，拒绝把异常片段发布到下游。
package worknode

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// TestWindowIsolation 跨界交互裁剪至局部时钟，空实例与空类别不传给下一步。
func TestWindowIsolation(t *testing.T) {
	call := operatortask.EpisodeCall{WindowStart: 8, WindowEnd: 16}
	const objects = `{"objects":[{"category":"杯","instances":[{"id":"obj_001","interactions":[{"start":7,"end":12}]},{"id":"obj_002","interactions":[{"start":16,"end":18}]}]},{"category":"碟","instances":[{"interactions":[]}]}]}`
	text, err := windowContext(objects, call)
	var result windowSummary
	if err != nil || json.Unmarshal([]byte(text), &result) != nil || result.Objects == nil || len(*result.Objects) != 1 {
		t.Fatal("类别过滤失败")
	}
	kept := (*result.Objects)[0].Instances
	if len(kept) != 1 || kept[0].ID != "obj_001" || len(kept[0].Interactions) != 1 {
		t.Fatal("未保留窗口内唯一的交互")
	}
	interaction := kept[0].Interactions[0]
	if interaction.Start != 0 || interaction.End != 4 {
		t.Fatal("物品时间没有对齐")
	}
	if _, err := windowContext("invalid", call); err == nil {
		t.Error("接受错误的上游输出")
	}
	step := entity.WorkflowRunStep{Position: 1}
	for _, tc := range []struct {
		kind, text string
		start      float64
	}{
		{"actions", "{}", 0},
		{"sop", "invalid", 0},
		{"objects", "{}", 0},
		{"other", "{}", 0},
		{"objects", objects, 1},
		{"actions", `{"segments":[],"task_description":"` + strings.Repeat("a", 65536) + `"}`, 0},
	} {
		call.Mapping.WindowKind = tc.kind
		call.WindowStart = tc.start
		if _, err := mergeWindows([]entity.WorkflowRunStep{step}, step, map[int]operatortask.EpisodeCall{1: call}, tc.text); err == nil {
			t.Error("无效窗口被合并", tc.kind)
		}
	}
}

// TestEpisodeProjection 只取声明的字段，缺失必填项不能生成样本，字段选择不能跨越值类型。
func TestEpisodeProjection(t *testing.T) {
	sample := mappingSample(t)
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
	call := operatortask.EpisodeCall{Select: "/tasks/0", Kind: TextType}
	if text, err := stepPayload(call, `{"tasks":["抓取"]}`); err != nil || string(text) != `"抓取"` {
		t.Error("无法选取任务")
	}
	for _, bad := range []string{"", "{", "{}", `{"tasks":42}`, `{"tasks":[]}`} {
		if _, err := stepPayload(call, bad); err == nil {
			t.Error("接受无效来源", bad)
		}
	}
	call.Select = ""
	call.Kind = "unknown"
	if _, err := stepPayload(call, ""); err == nil {
		t.Error("未知输入类型")
	}
	call.Mapping.SingleText = true
	for _, bad := range []string{"?", "[null]", "[]", `["a","b"]`} {
		if _, err := stepOutput(call, []byte(bad)); err == nil {
			t.Error("接受错误单值结果")
		}
	}
	call.Mapping.ActionSegments = true
	if err := ApplyResult(&sample, entity.WorkflowRunStep{OutputText: "bad"}, call); err == nil || len(sample.Annotations) != 0 {
		t.Error("无效动作已发布")
	}
}

// TestRejectInvalidPredecessor 拒绝跨条、未完成、无效位置和损坏的上游结果，派发前即停止。
func TestRejectInvalidPredecessor(t *testing.T) {
	service := new(Service)
	step := entity.WorkflowRunStep{Position: 2, Previous: 1, Episode: 7}
	calls := map[int]operatortask.EpisodeCall{
		1: {Mapping: operator.EpisodeMapping{WindowKind: "actions"}},
		2: {WindowEnd: 8, Kind: "video"},
	}
	for _, prior := range []entity.WorkflowRunStep{
		{Episode: 8, Status: stepCompleted},
		{Episode: 7, Status: stepPending},
		{Position: 1, Episode: 7, Status: stepCompleted, OutputText: "invalid"},
	} {
		if _, err := service.SubmitStep(t.Context(), step, []entity.WorkflowRunStep{prior}, calls, "request"); err == nil {
			t.Error("上游状态未拦截")
		}
	}
	step.Previous = 2
	if _, err := service.SubmitStep(t.Context(), step, nil, calls, "request"); err == nil {
		t.Error("允许引用自身")
	}
	sample := mappingSample(t)
	sample.Episode.Cameras[0].To = 132
	for _, camera := range []string{"front", "missing"} {
		plan := NewPlan(1)
		plan.Steps = []entity.WorkflowRunStep{{Episode: 7, Position: 1}}
		plan.Calls[1] = operatortask.EpisodeCall{Kind: "video", Camera: camera}
		if plan.SplitVideo([]dataset.PreviewSample{sample}, 2) == nil {
			t.Error("无效相机或超长片段被接受")
		}
	}
}
