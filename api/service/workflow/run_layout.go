// 本文件为本人回执投影不可变的画布布局和 Episode 编号。
package workflow

import (
	"context"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// RunLayout 仅含运行历史所需的快照字段，不包含私有绑定或录制地址。
type RunLayout struct {
	Nodes    []RunNode `json:"nodes"`
	Edges    []Edge    `json:"edges"`
	Episodes []int64   `json:"episodes"`
}

// RunNode 描述画布实例在受理时的名称、位置与节点定义版本。
type RunNode struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Version int     `json:"version"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
}

// runLayout 仅对已经通过本人回执查询的不可变编号读取布局。
func (s *RunService) runLayout(ctx context.Context, row entity.WorkflowRun) (RunLayout, error) {
	release, err := s.flows.release(ctx, row.WorkspaceID, row.WorkflowID, row.ReleaseVersion)
	if err != nil {
		return RunLayout{}, err
	}
	var graph Graph
	if err := json.Unmarshal(release.Graph, &graph); err != nil {
		return RunLayout{}, err
	}
	var snapshot dataset.ResultSnapshot
	if err := json.Unmarshal(row.Snapshot, &snapshot); err != nil {
		return RunLayout{}, err
	}
	view := RunLayout{Nodes: make([]RunNode, 0, len(graph.Nodes)), Edges: graph.Edges, Episodes: make([]int64, 0, len(snapshot.Samples))}
	for _, node := range graph.Nodes {
		view.Nodes = append(view.Nodes, RunNode{ID: node.ID, Name: node.Name, Version: node.Ref.Version, X: node.X, Y: node.Y})
	}
	for _, sample := range snapshot.Samples {
		view.Episodes = append(view.Episodes, sample.Episode.Index)
	}
	return view, nil
}
