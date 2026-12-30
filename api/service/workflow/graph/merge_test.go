// 本文件只使用内存中的录制身份和版本验证拓扑，不读取存储或创建任务。
package graph

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// testCatalog 提供无外部依赖的测试算子，避免图测试依赖真实模型。
type testCatalog struct{}

// Get 按原版本返回可运行的单节点声明。
func (testCatalog) Get(_ context.Context, ref worknode.Ref) (worknode.Detail, error) {
	return worknode.Detail{Summary: worknode.Summary{Ref: ref, Ready: true}}, nil
}

// TestSharedBranches 验证分叉祖先只执行一次，按本条录制输出完整依赖，局部运行不会选择旁支。
func TestSharedBranches(t *testing.T) {
	ref := worknode.Ref{ID: "test", Version: 1}
	canvas := Canvas{
		Nodes: []Node{
			{ID: "base", Ref: ref},
			{ID: "left", Ref: ref},
			{ID: "right", Ref: ref},
			{ID: "merge", Kind: Join},
			{ID: "after", Ref: ref},
		},
		Edges: []Edge{
			{"input", "base"}, {"base", "left"}, {"base", "right"},
			{"right", "merge"}, {"left", "merge"}, {"merge", "after"}, {"after", "output"},
		},
	}
	p, err := Compile(t.Context(), canvas, testCatalog{}, ModeAll, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Work) != 4 || p.Work[0].ID != "base" || p.Work[3].ID != "after" {
		t.Fatal("共享祖先重复或乱序")
	}
	ids := map[string]string{"input": "one"}
	inputs := map[string]dataset.ResultSnapshot{"input": {Samples: []dataset.PreviewSample{{ID: "a", Revision: "r"}}}}
	p.actions["base"] = true
	p.actions["left"] = true
	data, err := p.Resolve(ids, inputs)
	if err != nil || data.Actions[0] != "left" || !slices.Equal(data.Parents["after"], []string{"right", "left"}) {
		t.Fatalf("单侧复标或依赖丢失 %v", err)
	}
	p.actions["right"] = true
	if _, err = p.Resolve(ids, inputs); err == nil {
		t.Fatal("并行主轨冲突未被识别")
	}
	selected := p.nodes["merge"]
	selected.Primary = "right"
	p.nodes["merge"] = selected
	data, err = p.Resolve(ids, inputs)
	if err != nil || data.Actions[0] != "right" {
		t.Fatalf("未采用显式主轨 %v", err)
	}
	local, err := Compile(t.Context(), canvas, testCatalog{}, ModeThrough, "left")
	if err != nil || len(local.Work) != 2 || local.Work[1].ID != "left" {
		t.Fatalf("局部运行误选旁支 %v", err)
	}
}

// TestJoinIdentity 按录制身份配对，主轨来源改变不影响样本顺序，保留不同实例的同名标注。
func TestJoinIdentity(t *testing.T) {
	p := &Plan{}
	first := record{sample: dataset.PreviewSample{
		ID:          "a",
		Revision:    "v",
		Annotations: []dataset.Annotation{{ID: "common", Text: "ok"}},
	}}
	other := record{sample: dataset.PreviewSample{ID: "b", Revision: "v"}}
	annotated := first
	annotated.sample.Annotations = []dataset.Annotation{{ID: "common", Text: "ok"}, {ID: "new", Text: "ok"}}
	branches := map[string][]record{"a": {first, other}, "b": {other, annotated}}
	parents := []string{"a", "b"}
	rows, err := p.combine("merge", parents, branches, Join, "b")
	if err != nil || len(rows) != 2 || rows[0].sample.ID != "a" || len(rows[0].sample.Annotations) != 2 {
		t.Fatalf("主轨选择改变了顺序或重复写入 %v", err)
	}
	if _, err = p.combine("merge", parents, branches, Join, "gone"); err == nil {
		t.Fatal("允许断开的主轨")
	}
	for _, bad := range [][]record{
		{other},
		{other, {sample: dataset.PreviewSample{ID: "c"}}},
		{other, {sample: dataset.PreviewSample{ID: "a", Revision: "changed"}}},
		{other, {sample: dataset.PreviewSample{
			ID:          "a",
			Revision:    "v",
			Annotations: []dataset.Annotation{{ID: "common", Text: "conflict"}},
		}}},
	} {
		branches["b"] = bad
		if _, err = p.combine("merge", parents, branches, Join, ""); err == nil {
			t.Fatal("未拒绝冲突标注或不同录制")
		}
	}
	branches["b"] = nil
	for i := 0; i < dataset.MaxWorkflowEpisodes; i++ {
		branches["b"] = append(branches["b"], record{sample: dataset.PreviewSample{ID: strconv.Itoa(i)}})
	}
	if _, err = p.combine("append", parents, branches, Append, ""); err == nil {
		t.Fatal("超过整次运行的录制预算")
	}
}

// TestAppendThenJoin 验证前置算子只处理自身来源，汇合后两路工作共用追加后的序号。
func TestAppendThenJoin(t *testing.T) {
	ref := worknode.Ref{ID: "test", Version: 1}
	canvas := Canvas{
		Nodes: []Node{
			{ID: "extra", Kind: InputNode}, {ID: "before", Ref: ref}, {ID: "batch", Kind: Append},
			{ID: "a", Ref: ref}, {ID: "b", Ref: ref}, {ID: "join", Kind: Join},
		},
		Edges: []Edge{
			{"extra", "before"}, {"input", "batch"}, {"before", "batch"},
			{"batch", "a"}, {"batch", "b"}, {"a", "join"}, {"b", "join"}, {"join", "output"},
		},
	}
	p, err := Compile(t.Context(), canvas, testCatalog{}, ModeAll, "")
	if err != nil {
		t.Fatal(err)
	}
	inputs := map[string]dataset.ResultSnapshot{
		"input": {Samples: []dataset.PreviewSample{{ID: "one"}}},
		"extra": {Samples: []dataset.PreviewSample{{ID: "two"}}},
	}
	data, err := p.Resolve(map[string]string{"input": "d1", "extra": "d2"}, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Samples["before"]) != 1 || data.Samples["before"][0].Episode.Index != 1 || data.Counts["join"] != 2 || len(data.Samples["a"]) != 2 {
		t.Fatal("分支录制映射错误")
	}
	local, err := Compile(t.Context(), canvas, testCatalog{}, ModeNode, "before")
	if err != nil || !slices.Equal(local.Inputs, []string{"extra"}) {
		t.Fatalf("局部目标误读主输入 %v", err)
	}
}
