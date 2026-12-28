// 本文件校验工作流画布与首版线性执行约束。
package workflow

import (
	"context"
	"math"
	"regexp"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

const (
	// InputNode 是画布的固定数据集输入端点。
	InputNode = "input"
	// OutputNode 是画布的固定数据集输出端点。
	OutputNode = "output"
	// MaxNodes 限定一次发布可包含的工作节点数量。
	MaxNodes = 12
)

// Graph 保存执行连线；可视坐标随定义保存且不参与执行。
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Node 是工作节点版本在画布上的一次引用，可单独设置参数。
type Node struct {
	ID         string            `json:"id"`
	Ref        worknode.Ref      `json:"ref"`
	Parameters map[string]string `json:"parameters,omitempty"`
	X          float64           `json:"x"`
	Y          float64           `json:"y"`
}

// Edge 连接相邻节点的唯一数据集端口。
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// PlannedNode 是校验后按执行顺序排列的精确节点。
type PlannedNode struct {
	Node
	Name string        `json:"name"`
	Spec worknode.Spec `json:"spec"`
}

// nodeID 限制画布编号，使其可安全用于回执和日志。
var nodeID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

// plan 完整发布时编译一条输入到输出的链；草稿可留空或分段编辑。
func (s *Service) plan(ctx context.Context, graph Graph, complete bool) ([]PlannedNode, error) {
	if len(graph.Nodes) > MaxNodes || len(graph.Edges) > MaxNodes+1 {
		return nil, graphError("", "画布节点或连线超过上限")
	}
	indexed := make(map[string]Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if !nodeID.MatchString(node.ID) || node.ID == InputNode || node.ID == OutputNode || indexed[node.ID].ID != "" {
			return nil, graphError("", "节点编号无效或重复")
		}
		if node.Ref.ID == "" || node.Ref.Version < 1 || math.Abs(node.X) > 10000 || math.Abs(node.Y) > 10000 {
			return nil, graphError(node.ID, "请选择已发布工作节点并使用有效画布位置")
		}
		indexed[node.ID] = node
	}
	following := make(map[string]string)
	previous := make(map[string]string)
	for _, edge := range graph.Edges {
		if edge.From == edge.To || (edge.From != InputNode && indexed[edge.From].ID == "") || (edge.To != OutputNode && indexed[edge.To].ID == "") {
			return nil, graphError("", "连线必须从输出端口指向另一个节点的输入端口")
		}
		if following[edge.From] != "" || previous[edge.To] != "" {
			return nil, graphError(edge.From, "首版不支持分支或汇合")
		}
		following[edge.From] = edge.To
		previous[edge.To] = edge.From
	}
	for id := range indexed {
		for current, hops := id, 0; following[current] != ""; current, hops = following[current], hops+1 {
			if hops >= len(graph.Edges) {
				return nil, graphError(id, "画布不允许循环")
			}
		}
	}
	resolved := make(map[string]PlannedNode, len(indexed))
	for _, node := range graph.Nodes {
		item, err := s.nodes.Get(ctx, node.Ref)
		if err != nil {
			return nil, err
		}
		if complete && !item.Ready {
			return nil, graphError(node.ID, "工作节点目前不可运行："+item.BlockedBy)
		}
		if complete && !parametersMatch(node.Parameters, item.Spec.Parameters) {
			return nil, graphError(node.ID, "请填写工作节点声明的全部参数")
		}
		resolved[node.ID] = PlannedNode{Node: node, Name: item.Name, Spec: item.Spec}
	}
	if !complete {
		return nil, nil
	}
	chain := make([]PlannedNode, 0, len(indexed))
	for next := following[InputNode]; next != ""; next = following[next] {
		if next == OutputNode {
			if len(chain) > 0 && len(chain) == len(indexed) {
				return chain, nil
			}
			break
		}
		chain = append(chain, resolved[next])
	}
	return nil, graphError("", "请将输入数据集、全部工作节点和输出数据集连成一条链")
}

// parametersMatch 拒绝少填或提交节点未声明的字段。
func parametersMatch(values map[string]string, declared []string) bool {
	if len(values) != len(declared) {
		return false
	}
	for _, name := range declared {
		if !worknode.ValidText(values[name]) {
			return false
		}
	}
	return true
}

// graphError 为前端提供可定位的安全错误。
func graphError(node, message string) error {
	problem := domain.Problem("INVALID_GRAPH", "graph", message)
	problem.NodeID = node
	return problem
}
