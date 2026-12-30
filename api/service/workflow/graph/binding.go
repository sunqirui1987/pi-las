// 本文件校验工作节点声明和上游字段，保存草稿时不解析动态结果。
package graph

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"

	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
)

// Catalog 提供服务端校验所需的精确工作节点版本。
type Catalog interface {
	// Get 读取一个工作节点版本，不替换为最新版。
	Get(context.Context, worknode.Ref) (worknode.Detail, error)
}

// ValidateDraft 校验草稿的结构和字段并以服务端版本名称刷新卡片。
func ValidateDraft(ctx context.Context, canvas *Canvas, catalog Catalog) error {
	if _, err := indexGraph(*canvas); err != nil {
		return err
	}
	for i, node := range canvas.Nodes {
		if node.Kind != "" {
			switch node.Kind {
			case InputNode:
				canvas.Nodes[i].Name = "输入数据集"
			case Append:
				canvas.Nodes[i].Name = "追加数据集"
			case Join:
				canvas.Nodes[i].Name = "合并标注"
			}
			continue
		}
		item, err := catalog.Get(ctx, node.Ref)
		if err != nil {
			// 固定版本缺失时标注画布实例，不修改目录返回的共享错误。
			var problem *domain.Error
			if errors.As(err, &problem) && problem.Code == "NOT_FOUND" {
				missing := *problem
				missing.NodeID = node.ID
				return &missing
			}
			return err
		}
		if err := validateBindings(node, item); err != nil {
			return err
		}
		canvas.Nodes[i].Name = item.Name
	}
	return nil
}

// checkUpstreamFields 按本次实际执行顺序核对固定版本的输出，不读取数据集或运行算子。
func checkUpstreamFields(nodes []worknode.Instance) error {
	outputs := make(map[string]map[string]bool, len(nodes))
	for _, node := range nodes {
		fields := make(map[string]bool, len(node.Spec.Steps))
		for _, step := range node.Spec.Steps {
			for _, binding := range node.Selection(step).Bindings {
				if binding.Source == "upstream" && !outputs[binding.NodeID][binding.Output] {
					return graphError(node.ID, "步骤 "+step.Output+" 引用的上游字段 "+binding.Output+" 不存在，请重新选择输入来源")
				}
			}
			fields[step.Output] = true
		}
		outputs[node.ID] = fields
	}
	return nil
}

// validateBindings 校验槽位与来源形状；上游可达性和样本值在受理时检查。
func validateBindings(node Node, item worknode.Detail) error {
	if len(node.Steps) == 0 {
		return nil
	}
	if len(node.Steps) != 1 || len(item.Spec.Steps) != 1 || len(item.Fields) != 1 || node.Steps[0].Key != item.Spec.Steps[0].Key {
		return graphError(node.ID, "请使用算子声明的步骤")
	}
	selected := node.Steps[0]
	if err := binding.CheckSelection(selected, item.Fields[0].Templates); err != nil {
		return graphError(node.ID, err.Error())
	}
	for _, binding := range selected.Bindings {
		if !binding.Valid() || binding.Source == "upstream" && !nodeID.MatchString(binding.NodeID) {
			return graphError(node.ID, "步骤绑定无效")
		}
	}
	return nil
}
