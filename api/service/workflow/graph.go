// Package workflow 管理草稿、图校验和不可变版本，不负责执行。
package workflow

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

const (
	maxNodes = 128
	maxEdges = 512
)

var nodeID = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

// Node 固定算子版本和参数。
type Node struct {
	ID         string         `json:"id"`
	OperatorID string         `json:"operator_id"`
	Version    string         `json:"version"`
	Parameters map[string]any `json:"parameters,omitempty"`
}

// Edge 表达一个输出端口到一个输入端口的依赖。
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Graph 仅保存业务图，不包含画布坐标和界面状态。
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Empty 构造可暂存的空草稿，数组不会编码为 null。
func Empty() Graph {
	return Graph{Nodes: []Node{}, Edges: []Edge{}}
}

// SplitPort 分离图节点与端口；合法性由图校验保证。
func SplitPort(ref string) (node, port string) {
	node, port, _ = strings.Cut(ref, ".")
	return node, port
}

// Catalog 只需要查找公开算子版本，不获得私有地址。
type Catalog interface {
	// Resolve 为图校验读取指定标识及版本的公开声明，可解析平台内置节点。
	Resolve(context.Context, string, string) (operator.Version, error)
}

// indexedNode 汇集边校验所需节点和公开端口。
type indexedNode struct {
	node     Node
	operator operator.Version
}

// Validate 允许草稿不完整，保存版本时要求所有必需输入接通。
func Validate(ctx context.Context, graph Graph, catalog Catalog, complete bool) ([]Node, error) {
	if graph.Nodes == nil || graph.Edges == nil || len(graph.Nodes) > maxNodes || len(graph.Edges) > maxEdges {
		return nil, invalid("graph", "图缺少节点或连线数组，或超过大小限制")
	}
	nodes, err := indexNodes(ctx, graph, catalog, complete)
	if err != nil {
		return nil, err
	}
	incoming := make(map[string]int, len(nodes))
	targets := make(map[string]bool, len(graph.Edges))
	outgoing := make(map[string][]string, len(nodes))
	for _, edge := range graph.Edges {
		if err := validateEdge(edge, nodes, targets); err != nil {
			return nil, err
		}
		from, _ := SplitPort(edge.From)
		to, _ := SplitPort(edge.To)
		targets[edge.To] = true
		incoming[to]++
		outgoing[from] = append(outgoing[from], to)
	}
	if complete {
		if err := checkRequired(nodes, targets); err != nil {
			return nil, err
		}
	}
	ordered, err := topologicalOrder(graph.Nodes, incoming, outgoing)
	if err != nil {
		return nil, err
	}
	if complete {
		if err := checkDatasetChain(ordered, outgoing); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

// indexNodes 检查标识唯一性、公开版本和执行参数。
func indexNodes(ctx context.Context, graph Graph, catalog Catalog, complete bool) (map[string]indexedNode, error) {
	nodes := make(map[string]indexedNode, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if !nodeID.MatchString(node.ID) || nodes[node.ID].node.ID != "" {
			return nil, invalid("nodes.id", "节点标识无效或重复")
		}
		version, err := catalog.Resolve(ctx, node.OperatorID, node.Version)
		if err != nil && !operator.VersionMissing(err) {
			return nil, err
		}
		if err != nil {
			return nil, invalid(node.ID, "算子版本不可用")
		}
		if node.OperatorID != operator.Read && !version.HasDatasetPorts() {
			return nil, invalid(node.ID, "请选择采用数据集端口的广场算子")
		}
		if complete && version.Availability != "AVAILABLE" {
			return nil, invalid(node.ID, "算子版本不可用")
		}
		if complete {
			if err := operator.ValidateParameters(version, node.Parameters); err != nil {
				return nil, invalid(node.ID+".parameters", "节点参数不符合声明")
			}
		}
		nodes[node.ID] = indexedNode{node: node, operator: version}
	}
	return nodes, nil
}

// validateEdge 拒绝未声明的端口、重复输入及类型、粒度、字段不匹配。
func validateEdge(edge Edge, nodes map[string]indexedNode, targets map[string]bool) error {
	source, outputName := SplitPort(edge.From)
	destination, inputName := SplitPort(edge.To)
	output, outputOK := nodes[source].operator.Outputs[outputName]
	input, inputOK := nodes[destination].operator.Inputs[inputName]
	if !outputOK || !inputOK || targets[edge.To] {
		return invalid("edges", "端口不存在或输入端口已有连线")
	}
	if input.DataType != output.DataType || input.Unit != output.Unit {
		return invalid(edge.To, "端口数据类型或粒度不匹配")
	}
	for _, field := range input.Fields {
		if !slices.Contains(output.Fields, field) {
			return invalid(edge.To, fmt.Sprintf("上游未声明所需字段 %s", field))
		}
	}
	return nil
}

// checkRequired 保证有明确的输入来源，并校验所有必需端口。
func checkRequired(nodes map[string]indexedNode, targets map[string]bool) error {
	for id, indexed := range nodes {
		for port, declaration := range indexed.operator.Inputs {
			if declaration.Required && !targets[id+"."+port] {
				return invalid(id+"."+port, "必需输入未连接")
			}
		}
	}
	return nil
}

// checkDatasetChain 拒绝分叉、多源和无算子版本，确保最后一个算子的输出唯一。
func checkDatasetChain(nodes []Node, outgoing map[string][]string) error {
	if len(nodes) < 2 || nodes[0].OperatorID != operator.Read {
		return invalid("graph", "请连接一个数据集输入和至少一个广场算子")
	}
	for index, node := range nodes[1:] {
		previous := nodes[index]
		next := outgoing[previous.ID]
		if node.OperatorID == operator.Read || len(next) != 1 || next[0] != node.ID {
			return invalid(node.ID, "请将所有节点连成一条没有分支的数据集链")
		}
	}
	return nil
}

// ExecutionChain 重新核验已保存的版本是否满足正式执行的线性约束。
func (s *WorkflowService) ExecutionChain(ctx context.Context, id string, version int) ([]Node, error) {
	published, err := s.Version(ctx, id, version)
	if err != nil {
		return nil, err
	}
	return Validate(ctx, published.Graph, s.catalog, true)
}

// topologicalOrder 对就绪节点保留图中的声明顺序，回环时拒绝图。
func topologicalOrder(nodes []Node, incoming map[string]int, outgoing map[string][]string) ([]Node, error) {
	ordered := make([]Node, 0, len(nodes))
	for len(ordered) < len(nodes) {
		before := len(ordered)
		for _, node := range nodes {
			if incoming[node.ID] != 0 {
				continue
			}
			incoming[node.ID] = -1
			ordered = append(ordered, node)
			for _, target := range outgoing[node.ID] {
				incoming[target]--
			}
		}
		if before == len(ordered) {
			return nil, invalid("edges", "连线不能形成回环")
		}
	}
	return ordered, nil
}

// invalid 创建能定位到节点或端口的诊断。
func invalid(field, message string) error {
	return domain.Problem("INVALID_GRAPH", field, message)
}
