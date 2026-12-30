// 本文件验证非法连线不能进入任何执行计划。
package graph

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// TestInvalidConnections 拒绝孤立环、重复边、重复来源以及错误的预览连线。
func TestInvalidConnections(t *testing.T) {
	ref := worknode.Ref{ID: "test", Version: 1}
	graph := Canvas{
		Nodes:   []Node{{ID: "a", Ref: ref}, {ID: "b", Ref: ref}},
		Preview: &PreviewPosition{},
	}
	for _, edges := range [][]Edge{
		{{"a", "b"}, {"b", "a"}},
		{{"input", "a"}, {"input", "a"}},
		{{"input", "b"}, {"a", "b"}},
		{{"a", "preview"}},
		{{"preview", "a"}},
		{{"input", "preview"}, {"output", "preview"}},
		{{"output", "b"}},
	} {
		graph.Edges = edges
		if _, err := indexGraph(graph); err == nil {
			t.Errorf("应拒绝连线 %v", edges)
		}
	}
}
