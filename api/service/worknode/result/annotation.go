// 本文件把已经验证的输出追加到发布副本，保留原始输入。
package result

import (
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// Apply 在发布副本中追加命名输出，只有声明动作分段的步骤才更新动作轨道。
func Apply(sample *dataset.PreviewSample, step entity.WorkflowRunStep, call operatortask.EpisodeCall) error {
	id := step.RunID + "/" + step.NodeID + "/" + step.OutputField
	if call.Mapping.ActionSegments {
		if err := sample.ApplyActionSummary(step.OutputText); err != nil {
			return err
		}
		sample.PrimaryAction = id
	}
	annotation := dataset.Annotation{
		ID:         id,
		Node:       step.NodeName,
		Field:      step.OutputField,
		Kind:       call.Mapping.WindowKind,
		ValueType:  call.Output.Type,
		Semantic:   call.Output.Semantic,
		OperatorID: step.OperatorID,
		Text:       step.OutputText,
	}
	if step.OperatorID == "las_video_depth" {
		annotation.CameraKey = call.Camera
	}
	sample.Annotations = append(sample.Annotations, annotation)
	return sample.ValidateAnnotations()
}
