// 本文件将固定录制与算子绑定编译为有界的步骤及依赖位置。
package workflow

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

const (
	maxRunSteps           = 4096
	maxEpisodeAnnotations = 64
)

// compileSteps 保留每条 Episode 的执行顺序，只引用同一 Episode 的先前字段。
func (s *RunService) compileSteps(ctx context.Context, workspace string, plan []worknode.Instance, snapshot dataset.ResultSnapshot, mode string) (*worknode.Plan, error) {
	count := 0
	for _, node := range plan {
		count += len(node.Spec.Steps)
	}
	if count*len(snapshot.Samples) > maxRunSteps {
		return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "每次运行最多处理 4096 个算子步骤")
	}
	for _, sample := range snapshot.Samples {
		if mode == ModeAll && len(sample.Annotations)+count > maxEpisodeAnnotations {
			return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "每条 Episode 最多保留 64 条工作流标注")
		}
	}
	compiled := worknode.NewPlan(count * len(snapshot.Samples))
	for _, node := range plan {
		if err := s.nodes.AppendNode(ctx, workspace, compiled, node, snapshot.Samples); err != nil {
			var problem *domain.Error
			if !errors.As(err, &problem) {
				return nil, err
			}
			// 输入映射错误定位到画布，依赖故障保留原错误码和安全诊断。
			if problem.Code == "INVALID_INPUT" {
				return nil, graphError(node.ID, problem.Message)
			}
			located := *problem
			located.NodeID = node.ID
			return nil, errors.Join(&located, err)
		}
	}
	if err := compiled.SplitVideo(snapshot.Samples, maxRunSteps); err != nil {
		return nil, err
	}
	return compiled, nil
}
