// 本文件按整批去重结果分配验证示范，保留各机型独立的训练统计。
package training

import (
	"slices"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// TimelineConflict 只暴露样本编号和候选来源，不返回标注正文。
type TimelineConflict struct {
	Sample  string           `json:"sample_id"`
	Options []timelineOption `json:"options"`
}

// timelineOption 保留候选轨道的可核对位置和清空状态。
type timelineOption struct {
	Alias    string `json:"alias"`
	Position int    `json:"position"`
	Steps    int    `json:"steps"`
	Cleared  bool   `json:"cleared"`
	evidence dataset.TrainingEvidence
}

// selectTimelines 将同一录制的冲突选择纳入预检摘要，明确清空和从未标注分别处理。
func (p *Plan) selectTimelines(items []*observation, choices map[string]string) error {
	for _, o := range items {
		if len(o.options) == 0 {
			continue
		}
		first := o.options[0]
		different := false
		for _, opt := range o.options[1:] {
			if !slices.Equal(opt.evidence.Track, first.evidence.Track) || opt.Cleared != first.Cleared {
				different = true
			}
		}
		if !different {
			continue
		}
		p.Conflicts = append(p.Conflicts, TimelineConflict{Sample: o.id, Options: o.options})
		o.facts.Timeline = false
		o.facts.SubtaskFrames = 0
		for _, opt := range o.options {
			if choices[o.id] != opt.Alias {
				continue
			}
			if p.TimelineChoices == nil {
				p.TimelineChoices = make(map[string]string)
			}
			p.TimelineChoices[o.id] = opt.Alias
			o.facts.Timeline = opt.evidence.Timeline
			o.facts.SubtaskFrames = opt.evidence.SubtaskFrames
		}
	}
	if len(p.TimelineChoices) != len(choices) {
		return domain.Problem("INVALID_INPUT", "timeline_choices", "主轨选项已变化，请重新预检")
	}
	if len(p.Conflicts) > len(choices) {
		p.Issues = append(p.Issues, "请为冲突示范选择主轨，明确清空的示范也需确认")
	}
	return nil
}

// split 每种结构按全批唯一示范数计算验证名额，从末尾取整条示范。
func (p *Plan) split(groups int) {
	remaining := make([]int, groups+1)
	for _, src := range p.Sources {
		for _, pos := range src.Train {
			remaining[src.Groups[pos]]++
		}
	}
	for group, total := range remaining {
		if total > 1 && p.ValidationPercent > 0 {
			remaining[group] -= max(1, (total*p.ValidationPercent+50)/100)
		}
	}
	var trainWindows, hasValidation, validationWindows bool
	for i := range p.Sources {
		src := &p.Sources[i]
		retained := src.Train
		src.Train = []int{}
		for _, pos := range retained {
			group := src.Groups[pos]
			if remaining[group] > 0 {
				remaining[group]--
				src.Train = append(src.Train, pos)
				trainWindows = trainWindows || src.Lengths[pos] >= int64(p.Horizon)
			} else {
				src.Validation = append(src.Validation, pos)
				hasValidation = true
				validationWindows = validationWindows || src.Lengths[pos] >= int64(p.Horizon)
			}
		}
		if groups == 1 {
			src.Groups = nil
		}
	}
	if p.Template == "python" {
		return
	}
	if !trainWindows {
		p.Issues = append(p.Issues, "没有足够长的训练示范，请减小动作步数")
	}
	if hasValidation && !validationWindows {
		p.Issues = append(p.Issues, "没有足够长的验证示范，请调整验证比例或动作步数")
	}
}
