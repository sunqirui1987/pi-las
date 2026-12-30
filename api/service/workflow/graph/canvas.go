// Package graph 校验画布并编译本次需要的拓扑，不查询存储或调度任务。
package graph

import (
	"math"
	"regexp"
	"slices"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
)

const (
	// InputNode 是画布的固定数据集输入端点。
	InputNode = "input"
	// OutputNode 是画布的固定数据集输出端点。
	OutputNode = "output"
	// PreviewID 标识只读预览卡，不参与执行。
	PreviewID = "preview"
	// MaxNodes 限定一张画布的可添加节点总数。
	MaxNodes = 12
)

// PreviewPosition 只保存可选预览卡的位置，来源沿用画布连线。
type PreviewPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Canvas 保存执行连线；可视坐标随定义保存且不参与执行。
type Canvas struct {
	Primary string           `json:"primary,omitempty"`
	Preview *PreviewPosition `json:"preview,omitempty"`
	Nodes   []Node           `json:"nodes"`
	Edges   []Edge           `json:"edges"`
}

// Node 表示算子实例或数据节点。只有算子实例引用工作节点版本和参数。
type Node struct {
	Kind    string         `json:"kind,omitempty"`
	Primary string         `json:"primary,omitempty"`
	ID      string         `json:"id"`
	Ref     worknode.Ref   `json:"ref,omitzero"`
	Name    string         `json:"name,omitempty"`
	Steps   []binding.Step `json:"steps,omitempty"`
	X       float64        `json:"x"`
	Y       float64        `json:"y"`
}

// Edge 连接相邻节点的唯一数据集端口。
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// nodeID 限制画布编号，使其可安全用于回执和日志。
var nodeID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

const (
	// Join 按录制身份汇合不同分支的标注。
	Join = "join"
	// Append 依入边的保存顺序追加互不重复的录制。
	Append = "append"
)

// topology 用有序前驱记录连线，追加顺序只由保存的入边决定。
type topology struct {
	nodes   map[string]Node
	parents map[string][]string
}

// indexGraph 在保存时允许缺少来源，但禁止无效端口、重复边和孤立环。
func indexGraph(canvas Canvas) (*topology, error) {
	if len(canvas.Nodes) > MaxNodes || len(canvas.Edges) > 2*MaxNodes+2 {
		return nil, graphError("", "画布节点或连线超过上限")
	}
	t := &topology{nodes: map[string]Node{InputNode: {ID: InputNode, Kind: InputNode}}, parents: map[string][]string{}}
	for _, n := range canvas.Nodes {
		if !nodeID.MatchString(n.ID) || n.ID == OutputNode || n.ID == PreviewID || t.nodes[n.ID].ID != "" {
			return nil, graphError("", "节点编号无效或重复")
		}
		if math.Abs(n.X) > 10000 || math.Abs(n.Y) > 10000 {
			return nil, graphError(n.ID, "请选择有效画布位置")
		}
		switch n.Kind {
		case "":
			if n.Ref.ID == "" || n.Ref.Version < 1 || n.Primary != "" {
				return nil, graphError(n.ID, "请选择工作节点")
			}
		case InputNode, Join, Append:
			if n.Ref != (worknode.Ref{}) || len(n.Steps) != 0 || n.Primary != "" && n.Kind != Join {
				return nil, graphError(n.ID, "数据节点不能配置算子参数")
			}
		default:
			return nil, graphError(n.ID, "未知的节点类型")
		}
		t.nodes[n.ID] = n
	}
	if p := canvas.Preview; p != nil && (math.Abs(p.X) > 10000 || math.Abs(p.Y) > 10000) {
		return nil, graphError(PreviewID, "预览位置超出画布")
	}
	for _, e := range canvas.Edges {
		if e.From == e.To || slices.Contains(t.parents[e.To], e.From) {
			return nil, graphError(e.To, "不能重复连接或连接自身")
		}
		source, target := t.nodes[e.From], t.nodes[e.To]
		if e.To == PreviewID {
			if canvas.Preview == nil || source.Kind != InputNode && e.From != OutputNode || len(t.parents[e.To]) > 0 {
				return nil, graphError(PreviewID, "请连接一个输入或输出数据集进行预览")
			}
		} else {
			if source.ID == "" || target.Kind == InputNode || target.ID == "" && e.To != OutputNode {
				return nil, graphError("", "连线必须从输出端口指向另一个节点的输入端口")
			}
			if e.To != OutputNode && target.Kind == "" && len(t.parents[e.To]) > 0 {
				return nil, graphError(e.To, "工作节点已有输入，请先合并数据")
			}
		}
		t.parents[e.To] = append(t.parents[e.To], e.From)
	}
	if canvas.Primary != "" && !slices.Contains(t.parents[OutputNode], canvas.Primary) {
		return nil, graphError(OutputNode, "主时间线来源已断开，请重新选择")
	}
	for _, n := range canvas.Nodes {
		if n.Primary != "" && !slices.Contains(t.parents[n.ID], n.Primary) {
			return nil, graphError(n.ID, "主时间线来源已断开，请重新选择")
		}
		if t.depends(n.ID, n.ID, map[string]bool{}) {
			return nil, graphError(n.ID, "画布不允许循环")
		}
	}
	return t, nil
}

// depends 仅沿真实入边寻找已连通的祖先，走过的共享分支不再展开。
func (t *topology) depends(node, ancestor string, seen map[string]bool) bool {
	if seen[node] {
		return false
	}
	seen[node] = true
	for _, id := range t.parents[node] {
		if id == ancestor || t.depends(id, ancestor, seen) {
			return true
		}
	}
	return false
}

// graphError 为前端提供可定位的安全错误。
func graphError(node, message string) error {
	problem := domain.Problem("INVALID_GRAPH", "graph", message)
	problem.NodeID = node
	return problem
}
