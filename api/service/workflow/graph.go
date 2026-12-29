// 本文件校验工作流画布与首版线性执行约束。
package workflow

import (
	"context"
	"math"
	"regexp"
	"slices"
	"strings"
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
	ID         string                           `json:"id"`
	Ref        worknode.Ref                     `json:"ref"`
	Name       string                           `json:"name,omitempty"`
	Bindings   map[string]worknode.InputBinding `json:"bindings,omitempty"`
	Parameters map[string]string                `json:"parameters,omitempty"`
	X          float64                          `json:"x"`
	Y          float64                          `json:"y"`
}

// Edge 连接相邻节点的唯一数据集端口。
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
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
			return nil, nil, graphError(node.ID, "请选择工作节点并使用有效画布位置")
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
func (s *Service) plan(ctx context.Context, graph Graph, input RunRequest) ([]worknode.Instance, error) {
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
	resolved := make([]worknode.Instance, 0, len(chain))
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
		if err := validateBindings(node, item.Spec); err != nil {
			return nil, err
		}
		instance := worknode.Instance{
			ID:         node.ID,
			Ref:        node.Ref,
			Name:       item.Name,
			Spec:       item.Spec,
			Bindings:   node.Bindings,
			Parameters: node.Parameters,
		}
		for _, step := range item.Spec.Steps {
			binding := instance.Binding(step)
			if binding.Source == "parameter" && strings.TrimSpace(node.Parameters[binding.Field]) == "" {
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
		resolved = append(resolved, instance)
	}
	slices.Reverse(resolved)
	if err := checkUpstreamFields(resolved); err != nil {
		return nil, err
	}
	return resolved, nil
}

// checkUpstreamFields 按本次实际执行顺序核对固定版本的输出，不读取数据集或运行算子。
func checkUpstreamFields(nodes []worknode.Instance) error {
	outputs := make(map[string]map[string]bool, len(nodes))
	for _, node := range nodes {
		fields := make(map[string]bool, len(node.Spec.Steps))
		for _, step := range node.Spec.Steps {
			binding := node.Binding(step)
			if binding.Source == "upstream" && !outputs[binding.NodeID][binding.Field] {
				return graphError(node.ID, "步骤 "+step.Output+" 引用的上游字段 "+binding.Field+" 不存在，请重新选择输入来源")
			}
			fields[step.Output] = true
		}
		outputs[node.ID] = fields
	}
	return nil
}

// validateBindings 校验槽位与来源形状；上游可达性和样本值在受理时检查。
func validateBindings(node Node, spec worknode.Spec) error {
	for name, value := range node.Parameters {
		if !slices.Contains(spec.Parameters, name) || utf8.RuneCountInString(value) > worknode.MaxBindingCharacters {
			return graphError(node.ID, "节点参数未声明或超过长度限制")
		}
	}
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
		return graphError(node.ID, "包含节点定义未声明的绑定")
	}
	return nil
}

// validBinding 拒绝来源之外的字段以及未声明的参数或前序输出。
func validBinding(item worknode.InputBinding, parameters []string, outputs map[string]bool) bool {
	invalidView := item.View != "" && item.View != "fixed_camera" && item.View != "head_mounted"
	if invalidView || len(item.Camera) > 256 || utf8.RuneCountInString(item.Model) > 128 || len(item.Candidates) > 128 {
		return false
	}
	if item.Source == "literal" {
		return item.NodeID == "" && item.Field == "" && utf8.RuneCountInString(item.Text) <= worknode.MaxBindingCharacters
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
