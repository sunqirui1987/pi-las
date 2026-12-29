// 本文件将固定录制与文本绑定编译为有界的步骤及依赖位置。
package workflow

import (
	"fmt"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

const (
	maxRunSteps           = 256
	maxEpisodeAnnotations = 64
)

// compileSteps 保留每条 Episode 的执行顺序，只引用同一 Episode 的先前字段。
func compileSteps(plan []PlannedNode, snapshot dataset.ResultSnapshot, mode string) ([]entity.WorkflowRunStep, error) {
	count := 0
	for _, node := range plan {
		count += len(node.Spec.Steps)
	}
	if count*len(snapshot.Samples) > maxRunSteps {
		return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "每次运行最多处理 256 个算子步骤")
	}
	for _, sample := range snapshot.Samples {
		if mode == ModeAll && len(sample.Annotations)+count > maxEpisodeAnnotations {
			return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "每条 Episode 最多保留 64 条工作流标注")
		}
	}
	steps := make([]entity.WorkflowRunStep, 0, count*len(snapshot.Samples))
	positions := make([]map[string]int, len(snapshot.Samples))
	for index := range positions {
		positions[index] = make(map[string]int)
	}
	for _, node := range plan {
		for index, sample := range snapshot.Samples {
			for _, step := range node.Spec.Steps {
				compiled, err := compileStep(node, sample, step, positions[index])
				if err != nil {
					return nil, err
				}
				compiled.Position = len(steps) + 1
				steps = append(steps, compiled)
				positions[index][node.ID+"/"+step.Output] = compiled.Position
			}
		}
	}
	return steps, nil
}

// compileStep 解析静态值，记录动态字段的位置和稳定来源。
func compileStep(node PlannedNode, sample dataset.PreviewSample, step worknode.Step, positions map[string]int) (entity.WorkflowRunStep, error) {
	binding := node.binding(step)
	result := entity.WorkflowRunStep{
		Episode: sample.Episode.Index, NodeID: node.ID, NodeName: node.Name,
		OperatorID: step.OperatorID, OutputField: step.Output, Status: runPending,
		InputSource: binding.Source, InputField: binding.Field,
		Execution: worknode.ExecutionRevision(step.OperatorID),
		RecipeID:  node.Ref.ID, RecipeVersion: node.Ref.Version,
	}
	switch binding.Source {
	case "episode":
		// Episode 编号到文本是配方显式选择的映射。
		result.InputText = strconv.FormatInt(sample.Episode.Index, 10)
	case "literal":
		result.InputText = binding.Text
	case "parameter":
		result.InputText = node.Parameters[binding.Field]
	case "annotation":
		for _, annotation := range sample.Annotations {
			if annotation.ID == binding.Field {
				result.InputText = annotation.Text
				break
			}
		}
	case "previous":
		result.Previous = positions[node.ID+"/"+binding.Field]
	case "upstream":
		result.InputField = binding.NodeID + "/" + binding.Field
		result.Previous = positions[result.InputField]
	}
	if result.Previous == 0 && !worknode.ValidText(result.InputText) {
		problem := domain.Problem("INVALID_GRAPH", step.Output,
			fmt.Sprintf("Episode %d 的「%s」缺少可用的文本，或文本超过 80 字", sample.Episode.Index, step.Output))
		problem.NodeID = node.ID
		return result, problem
	}
	return result, nil
}
