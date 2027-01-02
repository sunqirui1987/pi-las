// 本文件在片段时间与录制时间之间转换提示和结果，不读取原始媒体。
package video

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// timedMark 保存三种契约共有的时间范围及其各自专用字段。
type timedMark struct {
	Start        float64  `json:"start"`
	End          float64  `json:"end"`
	SubtaskStart *float64 `json:"subtask_start,omitempty"`
	Subtask      string   `json:"subtask,omitempty"`
	Skill        string   `json:"skill,omitempty"`
	Description  string   `json:"description,omitempty"`
	Arm          string   `json:"arm,omitempty"`
	Evidence     string   `json:"evidence,omitempty"`
}

// offset 将片段内结果变换到 Episode 时间，限制末端的浮点误差。
func offset(marks []timedMark, call operatortask.EpisodeCall) {
	for i := range marks {
		marks[i].Start += call.WindowStart
		if at := marks[i].SubtaskStart; at != nil {
			shifted := *at + call.WindowStart
			marks[i].SubtaskStart = &shifted
		}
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
		if at := mark.SubtaskStart; at != nil {
			shifted := max(*at, call.WindowStart) - call.WindowStart
			mark.SubtaskStart = &shifted
		}
		mark.Start = max(mark.Start, call.WindowStart) - call.WindowStart
		mark.End = min(mark.End, call.WindowEnd) - call.WindowStart
		selected = append(selected, mark)
	}
	return selected
}

// Context 不把其他时间窗的提示传给当前片段，跨窗交互保留原始编号。
func Context(text string, call operatortask.EpisodeCall) (string, error) {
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

// Merge 只归并当前卡片中该输出的连续窗口，先前窗口的回执原样保留。
func Merge(steps []entity.WorkflowRunStep, last entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall, output string) (string, error) {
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
