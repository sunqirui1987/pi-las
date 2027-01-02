// 本文件解析各类标注包装，保留顺序、原始时间和同级标识。
package annotationquality

import (
	"encoding/json"
	"strings"
)

// annotationSegment 支持描述别名与嵌套列表。
type annotationSegment struct {
	ID           string              `json:"segment_id"`
	Start        *float64            `json:"start"`
	End          *float64            `json:"end"`
	Description  string              `json:"description"`
	Action       string              `json:"action_text"`
	Label        string              `json:"label"`
	Fine         string              `json:"fine_label"`
	SubtaskStart *float64            `json:"subtask_start,omitempty"`
	Subtask      string              `json:"subtask"`
	Caption      string              `json:"caption"`
	Text         string              `json:"text"`
	Segments     []annotationSegment `json:"segments"`
	Children     []annotationSegment `json:"sub_segments_info"`
	Annotations  []annotationSegment `json:"segment_annotations"`
	Info         []annotationSegment `json:"segments_info"`
	Actions      []annotationSegment `json:"actions"`
	Subtasks     []annotationSegment `json:"subtasks"`
	Items        []annotationSegment `json:"items"`
}

// children 按模板顺序选取包装对象的片段列表。
func (s *annotationSegment) children() []annotationSegment {
	for _, list := range [][]annotationSegment{s.Children, s.Segments, s.Annotations, s.Info, s.Actions, s.Subtasks, s.Items} {
		if list != nil {
			return list
		}
	}
	return nil
}

// Segment 使用全局顺序编号关联模型回复，嵌套不同父级可复用同一业务编号。
type Segment struct {
	Index        int      `json:"index"`
	ID           string   `json:"segment_id,omitempty"`
	Start        float64  `json:"start"`
	End          float64  `json:"end"`
	Description  string   `json:"description"`
	SubtaskStart *float64 `json:"subtask_start,omitempty"`
	Subtask      string   `json:"subtask,omitempty"`
}

// description 按字段优先级读取第一项有效描述。
func (s annotationSegment) description() string {
	for _, text := range []string{s.Description, s.Action, s.Fine, s.Subtask, s.Caption, s.Text, s.Label} {
		if v := strings.TrimSpace(text); v != "" {
			return v
		}
	}
	return ""
}

// parseAnnotation 支持自动识别、包装列表、单片段及无标注规则核验。
func (p *plan) parseAnnotation(input videoInput) error {
	raw := input.Annotation
	if len(raw) == 0 && p.Template == videoTemplate && p.Rule != "" {
		return nil
	}
	if len(raw) == 0 || (raw[0] != '[' && raw[0] != '{') {
		return invalid("annotation 需要标注对象或非空片段数组")
	}
	var entries []annotationSegment
	var wrapper annotationSegment
	var fields map[string]json.RawMessage
	array := raw[0] == '['
	if array {
		if json.Unmarshal(raw, &entries) != nil {
			return invalid("片段列表格式无效")
		}
	} else {
		if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(raw, &wrapper) != nil {
			return invalid("标注对象格式无效")
		}
		entries = wrapper.children()
	}
	format := input.Format
	if format == "" || format == "auto" {
		switch {
		case array:
			format = "segment_list"
		case entries != nil:
			format = "task_segment_list"
		case p.Template == videoTemplate:
			format = videoTemplate
		case p.Template == segmentTemplate:
			format = "segment_annotation"
		default:
			format = "segment_list"
		}
	}
	switch format {
	case videoTemplate:
		if array || p.Template != videoTemplate || entries != nil {
			return invalid("video_annotation 须为视频级标注对象")
		}
	case "segment_annotation":
		if array || p.Template != segmentTemplate || wrapper.Start == nil || entries != nil {
			return invalid("单片段格式必须提供 start 和 end，并使用片段描述模板")
		}
		entries = []annotationSegment{wrapper}
	case "segment_list", "task_segment_list":
		if format == "task_segment_list" && array {
			return invalid("task_segment_list 需要包含片段列表的对象")
		}
	default:
		return invalid("annotation_format 无效")
	}
	if format == videoTemplate || format == "task_segment_list" {
		for _, key := range []string{"task", "video_annotation", "video"} {
			if task, ok := fields[key]; ok {
				var nested map[string]json.RawMessage
				if json.Unmarshal(task, &nested) != nil || nested == nil {
					return invalid("任务信息须为对象")
				}
				fields = nested
				break
			}
		}
		if err := p.readGoal(fields, input.Options.Labels); err != nil {
			return err
		}
	}
	if format != videoTemplate {
		if err := p.flatten(entries, 1, 0); err != nil {
			return err
		}
	}
	if p.Template == videoTemplate && p.Goal == "" && p.Rule == "" {
		return invalid("视频级核验需要任务描述或 audit_rule")
	}
	return nil
}

// readGoal 将任务标签解释为标注声称的结果，规则和视频证据决定标注是否可信。
func (p *plan) readGoal(fields map[string]json.RawMessage, labels map[string]bool) error {
	for _, key := range []string{"description", "task_description", "caption", "text"} {
		if raw, ok := fields[key]; ok {
			if json.Unmarshal(raw, &p.Goal) != nil {
				return invalid("任务描述须为文字")
			}
			p.Goal = strings.TrimSpace(p.Goal)
			break
		}
	}
	if p.Template != videoTemplate {
		return nil
	}
	normalized := map[string]bool{}
	for key, value := range labels {
		key = strings.ToLower(strings.TrimSpace(key))
		if _, exists := normalized[key]; key == "" || exists {
			return invalid("annotation_label_map 不能含空标签或重复标签")
		}
		normalized[key] = value
	}
	for _, key := range []string{"result", "passed", "pass", "success", "succeeded", "is_success", "verdict", "annotation", "answer", "label", "value"} {
		raw, ok := fields[key]
		if !ok {
			continue
		}
		if p.Rule == "" {
			return invalid("核验结果标签时必须提供 audit_rule")
		}
		var value bool
		if raw[0] == '"' {
			var text string
			if json.Unmarshal(raw, &text) != nil {
				return invalid("任务结果标签无效")
			}
			label := strings.ToLower(strings.TrimSpace(text))
			var found bool
			value, found = normalized[label]
			if !found {
				switch label {
				case "true", "yes", "success", "succeeded", "pass", "passed", "1":
					value = true
				case "false", "no", "fail", "failed", "reject", "failure", "0":
					value = false
				default:
					return invalid("请在 annotation_label_map 中声明自定义任务结果标签")
				}
			}
		} else if string(raw) == "null" || json.Unmarshal(raw, &value) != nil {
			return invalid("任务结果须为布尔值或已映射的字符串")
		}
		p.Claim = &value
		break
	}
	return nil
}

// flatten 保留原视频秒数和顺序；省略起点时继承前段终点，重叠和空隙留待本地检查。
func (p *plan) flatten(entries []annotationSegment, depth int, start float64) error {
	if depth > 3 || len(entries) == 0 {
		return invalid("片段列表不能为空，最多嵌套三层")
	}
	seen := map[string]bool{}
	for _, s := range entries {
		if s.ID != "" && seen[s.ID] {
			return invalid("同级 segment_id 不能重复")
		}
		seen[s.ID] = true
		if s.Start != nil {
			start = *s.Start
		}
		if start < 0 || s.End != nil && *s.End < 0 {
			return invalid("片段时间不能为负")
		}
		if children := s.children(); children != nil {
			if err := p.flatten(children, depth+1, start); err != nil {
				return err
			}
			start = p.Segments[len(p.Segments)-1].End
		} else {
			if s.End == nil || *s.End <= start || s.description() == "" {
				return invalid("叶子片段需要有效描述，结束时间必须晚于起点")
			}
			if at := s.SubtaskStart; at != nil && (*at < 0 || *at > start || strings.TrimSpace(s.Subtask) == "") {
				return invalid("请检查子任务指令和生效起点")
			}
			if len(p.Segments) >= 600 {
				return invalid("最多 600 个叶子片段")
			}
			p.Segments = append(p.Segments, Segment{
				Index:        len(p.Segments) + 1,
				ID:           s.ID,
				Start:        start,
				End:          *s.End,
				Description:  s.description(),
				Subtask:      strings.TrimSpace(s.Subtask),
				SubtaskStart: s.SubtaskStart,
			})
		}
		if s.End != nil {
			start = *s.End
		}
	}
	return nil
}
