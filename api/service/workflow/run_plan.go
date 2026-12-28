// 本文件将已发布工作节点和固定录制编译为有界步骤。
package workflow

import (
	"strconv"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

const (
	maxRunSteps           = 256
	maxEpisodeAnnotations = 64
)

// compileSteps 按节点、Episode、算子步骤生成稳定的执行顺序。
func compileSteps(plan []PlannedNode, snapshot dataset.ResultSnapshot) ([]entity.WorkflowRunStep, error) {
	count := 0
	for _, node := range plan {
		count += len(node.Spec.Steps)
	}
	if count*len(snapshot.Samples) > maxRunSteps {
		return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "每次运行最多生成 256 个算子任务")
	}
	for _, sample := range snapshot.Samples {
		if len(sample.Annotations)+count > maxEpisodeAnnotations {
			return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "每条 Episode 最多保留 64 条工作流标注")
		}
	}
	steps := make([]entity.WorkflowRunStep, 0, count*len(snapshot.Samples))
	for _, node := range plan {
		for _, sample := range snapshot.Samples {
			outputs := make(map[string]int, len(node.Spec.Steps))
			for _, step := range node.Spec.Steps {
				position := len(steps) + 1
				previous := 0
				if step.Source == "previous" {
					previous = outputs[step.Field]
				}
				steps = append(steps, entity.WorkflowRunStep{Position: position, Episode: sample.Episode.Index, NodeID: node.ID,
					NodeName: node.Name, OperatorID: step.OperatorID, InputText: fixedText(node, sample.Episode.Index, step.Source, step.Field, step.Text),
					Previous: previous, OutputField: step.Output, Status: runPending})
				outputs[step.Output] = position
			}
		}
	}
	return steps, nil
}

// fixedText 保存静态映射；已有步骤的输出在运行时从原检查点读取。
func fixedText(node PlannedNode, episode int64, source, field, literal string) string {
	switch source {
	case "episode":
		return strconv.FormatInt(episode, 10)
	case "parameter":
		return node.Parameters[field]
	case "literal":
		return literal
	}
	return ""
}
