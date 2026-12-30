// 本文件按算子声明切分长视频，每个时间窗拥有独立任务，最后一个检查点合并相对时间。
package worknode

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// SplitVideo 按接近八秒的均匀窗口编排，防止最后一段只剩几毫秒。普通步骤引用合并后的最终位置。
func (p *Plan) SplitVideo(samples []dataset.PreviewSample, limit int) error {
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

// timedMark 保存三种契约共有的时间范围及其各自专用字段。
type timedMark struct {
	Start       float64 `json:"start"`
	End         float64 `json:"end"`
	Skill       string  `json:"skill,omitempty"`
	Description string  `json:"description,omitempty"`
	Arm         string  `json:"arm,omitempty"`
	Evidence    string  `json:"evidence,omitempty"`
}

// offset 将片段内结果变换到 Episode 时间，限制末端的浮点误差。
func offset(marks []timedMark, call operatortask.EpisodeCall) {
	for i := range marks {
		marks[i].Start += call.WindowStart
		marks[i].End = min(call.WindowEnd, marks[i].End+call.WindowStart)
	}
}

// instance 保存一次窗口内可追踪的物品，不猜测跨窗口的身份。
type instance struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Description  string      `json:"description"`
	Interactions []timedMark `json:"interactions"`
}

// category 按名称归并物品分组。
type category struct {
	Name      string     `json:"category"`
	Instances []instance `json:"instances"`
}

// windowSummary 表达三种视频结果，区分无该字段和合法空列表。
type windowSummary struct {
	Description string       `json:"task_description,omitempty"`
	Segments    *[]timedMark `json:"segments,omitempty"`
	Objects     *[]category  `json:"objects,omitempty"`
}

// localMarks 把同条上游输出裁到下游的半开时间窗，并转换为片段内秒数。
func localMarks(marks []timedMark, call operatortask.EpisodeCall) []timedMark {
	selected := make([]timedMark, 0, len(marks))
	for _, mark := range marks {
		if mark.End <= call.WindowStart || mark.Start >= call.WindowEnd {
			continue
		}
		mark.Start = max(mark.Start, call.WindowStart) - call.WindowStart
		mark.End = min(mark.End, call.WindowEnd) - call.WindowStart
		selected = append(selected, mark)
	}
	return selected
}

// windowContext 不把其他时间窗的提示传给当前片段，跨窗交互保留原始编号。
func windowContext(text string, call operatortask.EpisodeCall) (string, error) {
	var summary windowSummary
	if err := json.Unmarshal([]byte(text), &summary); err != nil {
		return "", domain.Problem("INVALID_INPUT", "source", "无法读取视频上游结果")
	}
	if summary.Segments != nil {
		marks := localMarks(*summary.Segments, call)
		summary.Segments = &marks
		summary.Description = ""
	}
	if summary.Objects != nil {
		groups := []category{}
		for _, group := range *summary.Objects {
			filtered := category{Name: group.Name}
			for _, obj := range group.Instances {
				obj.Interactions = localMarks(obj.Interactions, call)
				if len(obj.Interactions) > 0 {
					filtered.Instances = append(filtered.Instances, obj)
				}
			}
			if len(filtered.Instances) > 0 {
				groups = append(groups, filtered)
			}
		}
		summary.Objects = &groups
	}
	data, err := json.Marshal(summary)
	return string(data), err
}

// mergeWindows 只归并当前卡片中该输出的连续窗口，先前窗口的回执原样保留。
func mergeWindows(steps []entity.WorkflowRunStep, last entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall, output string) (string, error) {
	invalid := domain.Problem("OPERATOR_OUTPUT_INVALID", "output", "分窗结果缺失、不连续或合并后超过 64 KiB")
	start := last.Position - 1
	for start > 0 && calls[start].Partial {
		start--
	}
	groups := []category{}
	segments := []timedMark{}
	indices := make(map[string]int)
	descriptions := []string{}
	nextID := 1
	end := 0.0
	merged := windowSummary{}
	for _, step := range steps[start:last.Position] {
		call := calls[step.Position]
		if step.NodeID != last.NodeID || step.OutputField != last.OutputField || step.Episode != last.Episode || call.WindowStart != end {
			return "", invalid
		}
		end = call.WindowEnd
		value := step.OutputText
		if step.Position == last.Position {
			value = output
		}
		var part windowSummary
		if err := json.Unmarshal([]byte(value), &part); err != nil {
			return "", invalid
		}
		switch call.Mapping.WindowKind {
		case "actions", "sop":
			if part.Segments == nil {
				return "", invalid
			}
			offset(*part.Segments, call)
			segments = append(segments, (*part.Segments)...)
			merged.Segments = &segments
			if part.Description != "" {
				descriptions = append(descriptions, part.Description)
			}
		case "objects":
			if part.Objects == nil {
				return "", invalid
			}
			for _, g := range *part.Objects {
				key := strings.TrimSpace(g.Name)
				idx, found := indices[key]
				if !found {
					idx = len(groups)
					indices[key] = idx
					groups = append(groups, category{Name: key})
				}
				for _, obj := range g.Instances {
					obj.ID = fmt.Sprintf("obj_%03d", nextID)
					nextID++
					offset(obj.Interactions, call)
					groups[idx].Instances = append(groups[idx].Instances, obj)
				}
			}
			merged.Objects = &groups
		default:
			return "", invalid
		}
	}
	merged.Description = strings.Join(descriptions, "；")
	data, err := json.Marshal(merged)
	if err != nil || len(data) > 64<<10 {
		return "", invalid
	}
	return string(data), nil
}
