// Package video 切分按录制授权的视频步骤，保持跨节点依赖指向合并后的检查点。
package video

import (
	"math"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// Batch 保存按执行位置对应的步骤和调用快照。
type Batch struct {
	Steps []entity.WorkflowRunStep
	Calls map[int]operatortask.EpisodeCall
}

// SplitVideo 按接近八秒的均匀窗口编排，防止最后一段只剩几毫秒。普通步骤引用合并后的最终位置。
func (p *Batch) SplitVideo(samples []dataset.PreviewSample, limit int) error {
	byID := make(map[int64]dataset.PreviewSample, len(samples))
	for _, item := range samples {
		byID[item.Episode.Index] = item
	}
	original, calls := p.Steps, p.Calls
	p.Steps = nil
	p.Calls = make(map[int]operatortask.EpisodeCall)
	final := make(map[int]int)
	for _, step := range original {
		source := step.Position
		call := calls[source]
		count := 1
		var duration float64
		if call.Kind == "video" {
			_, seconds, err := dataset.WorkflowCamera(byID[step.Episode], call.Camera)
			if err != nil {
				return err
			}
			duration = seconds
			if call.Mapping.WindowKind != "" {
				count = int(math.Ceil(seconds / 8))
			} else if seconds > 120 {
				return domain.Problem("VIDEO_TOO_LONG", "camera", "该算子未声明长视频合并规则")
			}
		}
		if count+len(p.Steps) > limit {
			return domain.Problem("DATASET_LIMIT", "dataset_id", "分窗后超出步骤上限，请缩小输入批次")
		}
		call.Bindings = append([]operatortask.BoundField(nil), call.Bindings...)
		for i, binding := range call.Bindings {
			if binding.Position != 0 {
				pos := final[binding.Position]
				if pos == 0 {
					return domain.Problem("INVALID_INPUT", "source", "缺少已合并的上游窗口")
				}
				call.Bindings[i].Position = pos
			}
		}
		for part := 0; part < count; part++ {
			if count > 1 {
				call.WindowStart = duration * float64(part) / float64(count)
				call.WindowEnd = duration * float64(part+1) / float64(count)
				call.Partial = part < count-1
				if !call.Partial {
					call.WindowEnd = duration
				}
			}
			step.Position = len(p.Steps) + 1
			p.Steps = append(p.Steps, step)
			p.Calls[step.Position] = call
		}
		final[source] = step.Position
	}
	return nil
}
