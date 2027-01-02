// 本文件验证真实算子步骤编译后的窗口边界、字段依赖和时间偏移。
package video

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// TestWindowDependencies 长视频接近整段边界时不产生空尾窗，后续节点取最终汇总。
func TestWindowDependencies(t *testing.T) {
	sample := mappingSample(t)
	sample.Episode.Cameras[0].To = 19
	plan := testBatch(2)
	plan.Steps = []entity.WorkflowRunStep{{Position: 1, Episode: 7, NodeID: "n", OutputField: "actions"}, {Position: 2, Episode: 7, NodeID: "m"}}
	plan.Calls[1] = operatortask.EpisodeCall{Kind: "video", Camera: "front", Mapping: operator.EpisodeMapping{WindowKind: "actions"}}
	plan.Calls[2] = operatortask.EpisodeCall{Bindings: []operatortask.BoundField{{Position: 1}}}
	if err := plan.SplitVideo([]dataset.PreviewSample{sample}, 4); err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 4 || plan.Calls[4].Bindings[0].Position != 3 || plan.Calls[3].WindowEnd != 17 || plan.Calls[3].Partial {
		t.Fatal("分窗依赖位置错误")
	}
	const value = `{"task_description":"取物","segments":[{"skill":"Pick","description":"拿起","subtask":"取杯子","start":0.5,"subtask_start":0,"end":1}]}`
	plan.Steps[0].OutputText = value
	plan.Steps[1].OutputText = value
	output, err := Merge(plan.Steps, plan.Steps[2], plan.Calls, value)
	if err != nil {
		t.Fatal(err)
	}
	var summary windowSummary
	if json.Unmarshal([]byte(output), &summary) != nil || len(*summary.Segments) != 3 || (*summary.Segments)[2].Subtask != "取杯子" || (*summary.Segments)[2].Start != plan.Calls[3].WindowStart+0.5 || (*summary.Segments)[2].SubtaskStart == nil || *(*summary.Segments)[2].SubtaskStart != plan.Calls[3].WindowStart {
		t.Fatal("动作未按相对秒合并")
	}
}

// TestWindowObjects 验证跨窗重名实例不会错误互相覆盖，预算不足时不接受部分计划。
func TestWindowObjects(t *testing.T) {
	sample := mappingSample(t)
	sample.Episode.Cameras[0].To = 18
	plan := testBatch(1)
	plan.Steps = []entity.WorkflowRunStep{{Position: 1, Episode: 7, NodeID: "objects", OutputField: "objects"}}
	plan.Calls[1] = operatortask.EpisodeCall{Kind: "video", Camera: "front", Mapping: operator.EpisodeMapping{WindowKind: "objects"}}
	small := *plan
	if small.SplitVideo([]dataset.PreviewSample{sample}, 1) == nil {
		t.Fatal("超预算未拒绝")
	}
	if err := plan.SplitVideo([]dataset.PreviewSample{sample}, 2); err != nil {
		t.Fatal(err)
	}
	const value = `{"objects":[{"category":"杯","instances":[{"id":"obj_001","name":"杯子","description":"白色","interactions":[{"start":0,"end":2,"arm":"unknown","evidence":"触碰"}]}]}]}`
	plan.Steps[0].OutputText = value
	output, err := Merge(plan.Steps, plan.Steps[1], plan.Calls, value)
	var summary windowSummary
	if err != nil || json.Unmarshal([]byte(output), &summary) != nil || len(*summary.Objects) != 1 {
		t.Fatal("物品归组失败")
	}
	objects := (*summary.Objects)[0].Instances
	if len(objects) != 2 || objects[1].ID != "obj_002" || objects[1].Interactions[0].End != 10 {
		t.Fatal("物品时间或编号错误")
	}
}

// TestWindowContext 窗口端点相接不算交集，跨界动作以当前片段为零点。
func TestWindowContext(t *testing.T) {
	call := operatortask.EpisodeCall{WindowStart: 8, WindowEnd: 16}
	text, err := Context(`{"segments":[{"start":0,"end":8,"description":"上一段"},{"start":7,"end":10,"description":"当前段"},{"start":16,"end":18,"description":"下一段"}]}`, call)
	if err != nil || text != `{"segments":[{"start":0,"end":2,"description":"当前段"}]}` {
		t.Fatalf("时间窗错误 %v", err)
	}
}

// TestBatchWindowBudget 编排一千条录制和四千零九十六个步骤，验证每条下游仍指向本条的最后一窗。
func TestBatchWindowBudget(t *testing.T) {
	const total = 1000
	samples := make([]dataset.PreviewSample, total)
	plan := testBatch(2 * total)
	for i := range samples {
		sample := mappingSample(t)
		sample.Episode.Index = int64(i)
		// 96 条各四窗，剩余各三窗，另加每条一个下游步骤。
		sample.Episode.Cameras[0].To = 26
		if i < 96 {
			sample.Episode.Cameras[0].To = 34
		}
		samples[i] = sample
		position := i + 1
		plan.Steps = append(plan.Steps, entity.WorkflowRunStep{
			Position: position,
			NodeID:   "video",
			Episode:  int64(i),
		})
		plan.Calls[position] = operatortask.EpisodeCall{
			Kind: "video", Camera: "front",
			Mapping: operator.EpisodeMapping{WindowKind: "sop"},
		}
	}
	for i := range samples {
		plan.Steps = append(plan.Steps, entity.WorkflowRunStep{
			Position: total + i + 1,
			NodeID:   "downstream",
			Episode:  int64(i),
		})
		plan.Calls[total+i+1] = operatortask.EpisodeCall{Bindings: []operatortask.BoundField{{Position: i + 1}}}
	}
	limited := *plan
	if limited.SplitVideo(samples, 4095) == nil {
		t.Fatal("超过计划预算必须拒绝")
	}
	if err := plan.SplitVideo(samples, 4096); err != nil || len(plan.Steps) != 4096 {
		t.Fatalf("合法批次未接纳 %v", err)
	}
	for _, step := range plan.Steps[3096:] {
		source := plan.Steps[plan.Calls[step.Position].Bindings[0].Position-1]
		if source.Episode != step.Episode || plan.Calls[source.Position].Partial || source.NodeID != "video" {
			t.Fatal("上游检查点串条或指向中间窗口")
		}
	}
}

// TestWindowIsolation 跨界交互裁剪至局部时钟，空实例与空类别不传给下一步。
func TestWindowIsolation(t *testing.T) {
	call := operatortask.EpisodeCall{WindowStart: 8, WindowEnd: 16}
	const objects = `{"objects":[{"category":"杯","instances":[{"id":"obj_001","interactions":[{"start":7,"end":12}]},{"id":"obj_002","interactions":[{"start":16,"end":18}]}]},{"category":"碟","instances":[{"interactions":[]}]}]}`
	text, err := Context(objects, call)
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
	if _, err := Context("invalid", call); err == nil {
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
		if _, err := Merge([]entity.WorkflowRunStep{step}, step, map[int]operatortask.EpisodeCall{1: call}, tc.text); err == nil {
			t.Error("无效窗口被合并", tc.kind)
		}
	}
}

// TestInvalidCamera 拦截未知机位和不允许分段的超长片段。
func TestInvalidCamera(t *testing.T) {
	sample := mappingSample(t)
	sample.Episode.Cameras[0].To = 132
	for _, camera := range []string{"front", "missing"} {
		plan := testBatch(1)
		plan.Steps = []entity.WorkflowRunStep{{Episode: 7, Position: 1}}
		plan.Calls[1] = operatortask.EpisodeCall{Kind: "video", Camera: camera}
		if plan.SplitVideo([]dataset.PreviewSample{sample}, 2) == nil {
			t.Error("无效相机或超长片段被接受")
		}
	}
}

// testBatch 用独立的调用表验证分窗前后的编号。
func testBatch(count int) *Batch {
	return &Batch{Calls: make(map[int]operatortask.EpisodeCall, count)}
}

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
