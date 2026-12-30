// 本文件按目标从后向前收集可达分支，并校验当前工作节点版本和输出。
package graph

import (
	"context"
	"slices"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

const (
	// ModeAll 校验全部分支并发布。
	ModeAll = "all"
	// ModeThrough 计算到指定工作节点。
	ModeThrough = "through"
	// ModeNode 只重算目标，固定实际读取的上游缓存。
	ModeNode = "node"
)

// Plan 依赖顺序包含数据节点，只有 Work 中的节点需要提交任务。
type Plan struct {
	topology
	order   []string
	target  string
	primary string
	actions map[string]bool
	Work    []worknode.Instance
	Inputs  []string
}

// visit 按入边顺序展开某个目标，公共祖先只排入一次。
func (p *Plan) visit(id string, seen map[string]bool) error {
	if seen[id] {
		return nil
	}
	seen[id] = true
	node := p.nodes[id]
	parents := p.parents[id]
	switch node.Kind {
	case InputNode:
		p.Inputs = append(p.Inputs, id)
	case Join, Append:
		if len(parents) < 2 {
			return graphError(id, "请再接入一路数据")
		}
	default:
		if len(parents) == 0 {
			if id == OutputNode {
				return graphError(id, "请连接输出数据集")
			}
			return graphError(id, "请将该工作节点连接到输入数据集")
		}
	}
	// 直接汇入输出时沿用按节点编号排序的稳定执行次序。
	if id == OutputNode {
		slices.Sort(parents)
	}
	for _, up := range parents {
		if err := p.visit(up, seen); err != nil {
			return err
		}
	}
	p.order = append(p.order, id)
	return nil
}

// Compile 在读取录制前确定运行范围。局部运行忽略无关分支的配置。
func Compile(ctx context.Context, canvas Canvas, catalog Catalog, mode, target string) (*Plan, error) {
	t, err := indexGraph(canvas)
	if err != nil {
		return nil, err
	}
	switch mode {
	case ModeAll:
		if target != "" {
			return nil, domain.Problem("INVALID_INPUT", "mode", "运行全部无需指定目标节点")
		}
		target = OutputNode
	case ModeThrough, ModeNode:
		if !nodeID.MatchString(target) || target == InputNode || target == OutputNode {
			return nil, domain.Problem("INVALID_INPUT", "mode", "请选择有效的运行范围和目标节点")
		}
		if n := t.nodes[target]; n.ID == "" || n.Kind != "" {
			return nil, graphError(target, "请选择工作节点")
		}
	default:
		return nil, domain.Problem("INVALID_INPUT", "mode", "请选择有效的运行范围和目标节点")
	}
	p := &Plan{
		topology: *t,
		target:   target,
		primary:  canvas.Primary,
		actions:  map[string]bool{},
	}
	seen := map[string]bool{}
	if err := p.visit(target, seen); err != nil {
		return nil, err
	}
	if mode == ModeAll {
		for _, node := range canvas.Nodes {
			if !seen[node.ID] {
				return nil, graphError(node.ID, "请将该分支连接到输出数据集")
			}
		}
		if !seen[InputNode] {
			return nil, graphError(InputNode, "请连接输入数据集")
		}
	}
	needed := map[string]bool{target: true}
	for i := len(p.order) - 1; i >= 0; i-- {
		id := p.order[i]
		node := t.nodes[id]
		if id == OutputNode || node.Kind != "" || mode == ModeNode && !needed[id] {
			continue
		}
		item, err := catalog.Get(ctx, node.Ref)
		if err != nil {
			return nil, err
		}
		if !item.Ready {
			return nil, graphError(id, "工作节点目前不可运行："+item.BlockedBy)
		}
		if err := validateBindings(node, item); err != nil {
			return nil, err
		}
		if len(item.Fields) == 1 {
			p.actions[id] = item.Fields[0].ActionSegments
		}
		instance := worknode.Instance{
			ID:    id,
			Ref:   node.Ref,
			Name:  item.Name,
			Spec:  item.Spec,
			Steps: node.Steps,
		}
		for _, step := range item.Spec.Steps {
			for _, field := range instance.Selection(step).Bindings {
				if field.Source != "upstream" {
					continue
				}
				if !t.depends(id, field.NodeID, map[string]bool{}) {
					return nil, graphError(id, "输入只能引用已连通的上游节点")
				}
				needed[field.NodeID] = true
			}
		}
		p.Work = append(p.Work, instance)
	}
	slices.Reverse(p.Work)
	if err := checkUpstreamFields(p.Work); err != nil {
		return nil, err
	}
	return p, nil
}
