// 本文件在本地处理批次结果和采样帧，只将汇总发送给 Seed 解读。
package annotationquality

import (
	"encoding/json"
	"strings"
)

// batchSummary 按实际有效案例计数，保留人工复核量。
type batchSummary struct {
	Total    int     `json:"total_cases"`
	Passed   int     `json:"passed_cases"`
	Rejected int     `json:"rejected_cases"`
	Review   int     `json:"review_cases"`
	Rate     float64 `json:"pass_rate"`
}

// prepareBatch 只读取内联案例 ID 和已确认的质检结论，禁止以外部清单地址代替内容。
func (p *plan) prepareBatch(raw json.RawMessage) error {
	var input struct {
		Batch struct {
			ID      string            `json:"batch_id"`
			Results []json.RawMessage `json:"results"`
		} `json:"batch"`
	}
	if err := decode(raw, &input); err != nil {
		return err
	}
	cases := input.Batch.Results
	if len(cases) == 0 || len(cases) > 2000 {
		return invalid("batch.results 需要 1 至 2000 个内联案例")
	}
	counts := &batchSummary{Total: len(cases)}
	seen := map[string]bool{}
	for _, rawCase := range cases {
		var item struct {
			ID     string `json:"case_id"`
			Result struct {
				Verdict string `json:"verdict"`
			} `json:"audit_result"`
		}
		if json.Unmarshal(rawCase, &item) != nil || strings.TrimSpace(item.ID) == "" || seen[item.ID] {
			return invalid("批次中每项需要唯一且非空的 case_id")
		}
		seen[item.ID] = true
		switch item.Result.Verdict {
		case pass:
			counts.Passed++
		case reject:
			counts.Rejected++
		case review:
			counts.Review++
		default:
			return invalid("audit_result.verdict 需要 PASS、REJECT 或 REVIEW")
		}
	}
	counts.Rate = float64(counts.Passed) / float64(counts.Total)
	p.Batch = counts
	return nil
}

// gap 将首个缺失帧到重新出现的时间表示为左闭右开秒区间。
type gap struct {
	Track  string  `json:"track_id"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Frames int     `json:"missing_frames"`
}

// poseSummary 使用输入帧索引和采样频率计算可定位的骨架缺失区间。
type poseSummary struct {
	Samples int   `json:"sampled_frames"`
	Tracks  int   `json:"tracks"`
	Gaps    []gap `json:"gaps"`
}

// preparePose 检查等间距采样的同一轨迹在两次可见之间的缺帧，首尾不可见不推断缺失。
func (p *plan) preparePose(raw json.RawMessage) error {
	var input struct {
		FPS     float64 `json:"fps"`
		Minimum int     `json:"minimum_missing_frames"`
		Stride  int     `json:"sampling_stride"`
		Frames  []struct {
			Index *int `json:"source_frame_index"`
			Hands []struct {
				Track string `json:"track_id"`
			} `json:"hands"`
		} `json:"frames"`
	}
	input.Minimum = 1
	input.Stride = 1
	if json.Unmarshal(raw, &input) != nil || input.FPS < 0.001 || input.FPS > 1000 || len(input.Frames) < 2 || input.Minimum < 1 || input.Stride < 1 || input.Stride > 1000000 {
		return invalid("手部姿态请提供 fps、至少两帧 frames，采样步长和缺帧阈值须为正整数")
	}
	summary := &poseSummary{Samples: len(input.Frames), Gaps: []gap{}}
	previous := -1
	last := map[string]int{}
	for _, frame := range input.Frames {
		if frame.Index == nil || *frame.Index < 0 || *frame.Index > 1<<32 || *frame.Index <= previous || frame.Hands == nil || len(frame.Hands) > 2 {
			return invalid("帧索引须为非负递增整数，每帧 hands 包含零至两只手")
		}
		index := *frame.Index
		if previous >= 0 && (index-previous)%input.Stride != 0 {
			return invalid("帧索引与 sampling_stride 不匹配")
		}
		previous = index
		for _, hand := range frame.Hands {
			prior, ok := last[hand.Track]
			if strings.TrimSpace(hand.Track) == "" || ok && prior == index {
				return invalid("手部 track_id 不能为空或在同一帧重复")
			}
			last[hand.Track] = index
			missing := (index-prior)/input.Stride - 1
			if ok && missing >= input.Minimum {
				summary.Gaps = append(summary.Gaps, gap{
					Track:  hand.Track,
					Start:  float64(prior+input.Stride) / input.FPS,
					End:    float64(index) / input.FPS,
					Frames: missing,
				})
			}
		}
	}
	summary.Tracks = len(last)
	if summary.Tracks == 0 {
		return invalid("未找到可检查的手部轨迹")
	}
	p.Pose = summary
	return nil
}
