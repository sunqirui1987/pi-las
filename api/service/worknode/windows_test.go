// 本文件验证真实算子步骤编译后的窗口边界、字段依赖和时间偏移。
package worknode

import (
	"encoding/json"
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
	plan := NewPlan(2)
	plan.Steps = []entity.WorkflowRunStep{{Position: 1, Episode: 7, NodeID: "n", OutputField: "actions"}, {Position: 2, Episode: 7, NodeID: "m"}}
	plan.Calls[1] = operatortask.EpisodeCall{Kind: "video", Camera: "front", Mapping: operator.EpisodeMapping{WindowKind: "actions"}}
	plan.Calls[2] = operatortask.EpisodeCall{Bindings: []operatortask.BoundField{{Position: 1}}}
	if err := plan.SplitVideo([]dataset.PreviewSample{sample}, 4); err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 4 || plan.Calls[4].Bindings[0].Position != 3 || plan.Calls[3].WindowEnd != 17 || plan.Calls[3].Partial {
		t.Fatal("分窗依赖位置错误")
	}
	const value = `{"task_description":"取物","segments":[{"skill":"Pick","description":"拿起","start":0,"end":1}]}`
	plan.Steps[0].OutputText = value
	plan.Steps[1].OutputText = value
	output, err := mergeWindows(plan.Steps, plan.Steps[2], plan.Calls, value)
	if err != nil {
		t.Fatal(err)
	}
	var summary windowSummary
	if json.Unmarshal([]byte(output), &summary) != nil || len(*summary.Segments) != 3 || (*summary.Segments)[2].Start != plan.Calls[3].WindowStart {
		t.Fatal("动作未按相对秒合并")
	}
}

// TestWindowObjects 验证跨窗重名实例不会错误互相覆盖，预算不足时不接受部分计划。
func TestWindowObjects(t *testing.T) {
	sample := mappingSample(t)
	sample.Episode.Cameras[0].To = 18
	plan := NewPlan(1)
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
	output, err := mergeWindows(plan.Steps, plan.Steps[1], plan.Calls, value)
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
	text, err := windowContext(`{"segments":[{"start":0,"end":8,"description":"上一段"},{"start":7,"end":10,"description":"当前段"},{"start":16,"end":18,"description":"下一段"}]}`, call)
	if err != nil || text != `{"segments":[{"start":0,"end":2,"description":"当前段"}]}` {
		t.Fatalf("时间窗错误 %v", err)
	}
}

// TestSelectJSON 保证同条嵌套字段选择不损失精度或允许未声明的脚本。
func TestSelectJSON(t *testing.T) {
	const source = `{"a/b":[{"~value":12345678901234567890,"name":"拾取"}]}`
	value, err := selectJSON(source, "/a~1b/0/~0value", "json")
	if err != nil || value != "12345678901234567890" {
		t.Fatal("整数精度丢失")
	}
	value, err = selectJSON(source, "/a~1b/0/name", TextType)
	if err != nil || value != "拾取" {
		t.Fatal("未读取字符串")
	}
	for _, path := range []string{"bad", "/~3", "/a~1b/01", "/a~1b/0/missing"} {
		if _, err := selectJSON(source, path, TextType); err == nil {
			t.Fatalf("错误路径未拒绝 %s", path)
		}
	}
}

// TestBatchWindowBudget 编排一千条录制和四千零九十六个步骤，验证每条下游仍指向本条的最后一窗。
func TestBatchWindowBudget(t *testing.T) {
	const total = 1000
	samples := make([]dataset.PreviewSample, total)
	plan := NewPlan(2 * total)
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
