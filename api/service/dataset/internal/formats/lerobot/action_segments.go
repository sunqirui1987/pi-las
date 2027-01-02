// 本文件校验 Episode 索引的动作标注，不读取视频或调整媒体时间。
package lerobot

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/parquet-go/parquet-go"
)

const (
	actionSegmentsColumn      = "pi_las/action_segments"
	maxActionSegments         = 128
	maxActionSegmentBytes     = 64 << 10
	maxActionSkillBytes       = 128
	maxActionDescriptionBytes = 1024
)

// ActionSegment 是 Episode 相对秒数构成的左闭右开区间。
type ActionSegment struct {
	Start        float64  `json:"start"`
	End          float64  `json:"end"`
	SubtaskStart *float64 `json:"subtask_start,omitempty"`
	Subtask      string   `json:"subtask,omitempty"`
	Skill        string   `json:"skill"`
	Description  string   `json:"description"`
}

// InstructionStart 将指令生效时间与动作观察起点分开，兼容旧标注。
func (s ActionSegment) InstructionStart() float64 {
	if s.SubtaskStart != nil {
		return *s.SubtaskStart
	}
	return s.Start
}

// indexedActionSegment 区分缺失的时间字段和合法的零秒起点。
type indexedActionSegment struct {
	Start        *float64 `json:"start"`
	End          *float64 `json:"end"`
	SubtaskStart *float64 `json:"subtask_start,omitempty"`
	Subtask      string   `json:"subtask,omitempty"`
	Skill        string   `json:"skill"`
	Description  string   `json:"description"`
}

// readActionSegments 只接受一个可空字符串字段。格式错误不回显录制正文。
func readActionSegments(columns parquetColumns, row parquet.Row, duration float64) ([]ActionSegment, error) {
	if _, present := columns[actionSegmentsColumn]; !present {
		return nil, nil
	}
	values := columns.values(row, actionSegmentsColumn)
	if len(values) != 1 {
		return nil, invalidDataset("Episode 动作分段必须为单个可空字符串")
	}
	value := values[0]
	if value.IsNull() {
		return nil, nil
	}
	if value.Kind() != parquet.ByteArray {
		return nil, invalidDataset("Episode 动作分段必须为字符串")
	}
	body := value.ByteArray()
	if len(body) == 0 {
		return nil, nil
	}
	return DecodeActionSegments(body, duration)
}

// DecodeActionSegments 按原顺序读取区间，允许留白，拒绝越界或重叠。
func DecodeActionSegments(body []byte, duration float64) ([]ActionSegment, error) {
	if len(body) > maxActionSegmentBytes || !utf8.Valid(body) {
		return nil, invalidDataset("Episode 动作分段编码无效或超过大小限制")
	}
	var entries []indexedActionSegment
	if err := json.Unmarshal(body, &entries); err != nil || entries == nil || len(entries) > maxActionSegments {
		return nil, invalidDataset("Episode 动作分段必须为不超过 128 段的 JSON 数组")
	}
	segments := make([]ActionSegment, 0, len(entries))
	var previousEnd float64
	for _, entry := range entries {
		if entry.Start == nil || entry.End == nil || !finite(*entry.Start) || !finite(*entry.End) ||
			*entry.Start < previousEnd || *entry.End <= *entry.Start || *entry.End > duration {
			return nil, invalidDataset("Episode 动作分段时间缺失、重叠或超出录制时长")
		}
		if len(entry.Subtask) > maxActionDescriptionBytes || strings.ContainsRune(entry.Subtask, 0) {
			return nil, invalidDataset("子任务指令含无效字符或超过 1024 字节")
		}
		skill := strings.TrimSpace(entry.Skill)
		description := strings.TrimSpace(entry.Description)
		subtask := strings.TrimSpace(entry.Subtask)
		if at := entry.SubtaskStart; at != nil && (subtask == "" || !finite(*at) || *at < previousEnd || *at > *entry.Start) {
			return nil, invalidDataset("子任务生效时间须在上一段结束与本段动作开始之间，且指令不能为空")
		}
		// 原生语言指令和人工指令可以没有技能名，纯动作仍需名称与说明。
		if (subtask == "" && (skill == "" || description == "")) || len(skill) > maxActionSkillBytes || len(description) > maxActionDescriptionBytes {
			return nil, invalidDataset("Episode 动作分段的动作名称或说明无效")
		}
		segments = append(segments, ActionSegment{
			Start:        *entry.Start,
			End:          *entry.End,
			Skill:        skill,
			Description:  description,
			Subtask:      subtask,
			SubtaskStart: entry.SubtaskStart,
		})
		previousEnd = *entry.End
	}
	return segments, nil
}
