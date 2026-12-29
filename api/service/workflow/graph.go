// 本文件校验工作流画布与首版线性执行约束。
package workflow

import (
	"context"
	"math"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

const (
	// InputNode 是画布的固定数据集输入端点。
	InputNode = "input"
	// OutputNode 是画布的固定数据集输出端点。
	OutputNode = "output"
	// MaxNodes 限定一次运行可包含的工作节点数量。
	MaxNodes = 12
)

// Graph 保存执行连线；可视坐标随定义保存且不参与执行。
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Node 是工作节点版本在画布上的一次引用，可单独设置参数。
type Node struct {
	ID         string                  `json:"id"`
	Ref        worknode.Ref            `json:"ref"`
	Name       string                  `json:"name,omitempty"`
	Bindings   map[string]InputBinding `json:"bindings,omitempty"`
	Parameters map[string]string       `json:"parameters,omitempty"`
	X          float64                 `json:"x"`
	Y          float64                 `json:"y"`
}

// InputBinding 按步骤输出键覆盖该步骤的文本输入来源。
type InputBinding struct {
	Source string `json:"source"`
	NodeID string `json:"node_id,omitempty"`
	Field  string `json:"field,omitempty"`
	Text   string `json:"text,omitempty"`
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

// indexGraph 校验拓扑；保存时允许画布未连接。
func indexGraph(graph Graph) (map[string]Node, map[string]string, error) {
	if len(graph.Nodes) > MaxNodes || len(graph.Edges) > MaxNodes+1 {
		return nil, nil, graphError("", "画布节点或连线超过上限")
	}
	indexed := make(map[string]Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if !nodeID.MatchString(node.ID) || node.ID == InputNode || node.ID == OutputNode || indexed[node.ID].ID != "" {
			return nil, nil, graphError("", "节点编号无效或重复")
		}
		if node.Ref.ID == "" || node.Ref.Version < 1 || math.Abs(node.X) > 10000 || math.Abs(node.Y) > 10000 {
			return nil, nil, graphError(node.ID, "请选择已发布工作节点并使用有效画布位置")
		}
		indexed[node.ID] = node
	}
	following := make(map[string]string)
	previous := make(map[string]string)
	for _, edge := range graph.Edges {
		if edge.From == edge.To || (edge.From != InputNode && indexed[edge.From].ID == "") || (edge.To != OutputNode && indexed[edge.To].ID == "") {
			return nil, nil, graphError("", "连线必须从输出端口指向另一个节点的输入端口")
		}
		if following[edge.From] != "" || previous[edge.To] != "" {
			return nil, nil, graphError(edge.From, "首版不支持分支或汇合")
		}
		following[edge.From] = edge.To
		previous[edge.To] = edge.From
	}
	for id := range indexed {
		for current, hops := id, 0; following[current] != ""; current, hops = following[current], hops+1 {
			if hops >= len(graph.Edges) {
				return nil, nil, graphError(id, "画布不允许循环")
			}
		}
	}
	return indexed, following, nil
}

// plan 沿输入链编译指定范围；仅运行目标时跳过其未消费的上游。
func (s *Service) plan(ctx context.Context, graph Graph, input RunRequest) ([]PlannedNode, error) {
	indexed, following, err := indexGraph(graph)
	if err != nil {
		return nil, err
	}
	chain := make([]Node, 0, len(indexed))
	positions := make(map[string]int)
	next := following[InputNode]
	for next != "" && next != OutputNode {
		positions[next] = len(chain)
		chain = append(chain, indexed[next])
		if input.Mode != ModeAll && next == input.TargetNodeID {
			break
		}
		next = following[next]
	}
	if input.Mode == ModeAll && (next != OutputNode || len(chain) != len(indexed)) {
		return nil, graphError("", "请将输入数据集、全部工作节点和输出数据集连成一条链")
	}
	if input.Mode != ModeAll && next != input.TargetNodeID {
		return nil, graphError(input.TargetNodeID, "请选择与输入数据集连通的工作节点")
	}
	needed := map[string]bool{input.TargetNodeID: true}
	resolved := make([]PlannedNode, 0, len(chain))
	for i := len(chain) - 1; i >= 0; i-- {
		node := chain[i]
		if input.Mode == ModeNode && !needed[node.ID] {
			continue
		}
		item, err := s.nodes.Get(ctx, node.Ref)
		if err != nil {
			return nil, err
		}
		if !item.Ready {
			return nil, graphError(node.ID, "工作节点目前不可运行："+item.BlockedBy)
		}
		for _, step := range item.Spec.Steps {
			binding := node.binding(step)
			if binding.Source == "parameter" && !worknode.ValidText(node.Parameters[binding.Field]) {
				return nil, graphError(node.ID, "请填写步骤使用的参数："+binding.Field)
			}
			if binding.Source != "upstream" {
				continue
			}
			position, exists := positions[binding.NodeID]
			if !exists || position >= i {
				return nil, graphError(node.ID, "输入只能引用已连通的上游节点")
			}
			needed[binding.NodeID] = true
		}
		resolved = append(resolved, PlannedNode{Node: node, Name: item.Name, Spec: item.Spec})
	}
	slices.Reverse(resolved)
	return resolved, nil
}

// binding 以配方为默认来源，画布实例可按输入键覆盖。
func (n Node) binding(step worknode.Step) InputBinding {
	if binding, ok := n.Bindings[step.Output]; ok {
		return binding
	}
	return InputBinding{Source: step.Source, Field: step.Field, Text: step.Text}
}

// validateBindings 校验槽位与来源形状；上游可达性和样本值在受理时检查。
func validateBindings(node Node, spec worknode.Spec) error {
	outputs := make(map[string]bool)
	checked := 0
	for _, step := range spec.Steps {
		if item, exists := node.Bindings[step.Output]; exists {
			if !validBinding(item, spec.Parameters, outputs) {
				return graphError(node.ID, "步骤绑定无效："+step.Output)
			}
			checked++
		}
		outputs[step.Output] = true
	}
	if checked != len(node.Bindings) {
		return graphError(node.ID, "包含配方未声明的绑定")
	}
	return nil
}

// validBinding 拒绝来源之外的字段以及未声明的参数或前序输出。
func validBinding(item InputBinding, parameters []string, outputs map[string]bool) bool {
	if item.Source == "literal" {
		return item.NodeID == "" && item.Field == "" && utf8.RuneCountInString(item.Text) <= 80
	}
	if item.Text != "" || (item.Source != "upstream" && item.NodeID != "") {
		return false
	}
	switch item.Source {
	case "episode":
		return item.Field == ""
	case "parameter":
		return slices.Contains(parameters, item.Field)
	case "previous":
		return outputs[item.Field]
	case "annotation":
		return len(item.Field) > 0 && len(item.Field) <= 180
	case "upstream":
		return nodeID.MatchString(item.NodeID) && worknode.ValidField(item.Field)
	default:
		return false
	}
}

// graphError 为前端提供可定位的安全错误。
func graphError(node, message string) error {
	problem := domain.Problem("INVALID_GRAPH", "graph", message)
	problem.NodeID = node
	return problem
}
