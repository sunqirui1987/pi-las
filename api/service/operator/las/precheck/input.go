// 本文件校验视频、文本和 IMU 预检输入，保留各检测项的专有选项。
package precheck

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// inputSpec 按来源类型隔离视频、惯性数据和文本。
type inputSpec struct {
	ID     *string         `json:"id"`
	Type   string          `json:"type"`
	Format string          `json:"format"`
	Video  string          `json:"video_uri"`
	IMU    string          `json:"imu_uri"`
	CSV    json.RawMessage `json:"imu_csv"`
	Text   string          `json:"text"`
}

// viewSpec 描述一个输入视频的整幅、裁剪区域或 MCAP 主题。
type viewSpec struct {
	ID    *string `json:"id"`
	Video string  `json:"video"`
	Topic string  `json:"topic"`
	Crop  *struct {
		X      *float64 `json:"x"`
		Y      *float64 `json:"y"`
		Width  float64  `json:"width"`
		Height float64  `json:"height"`
	} `json:"crop"`
}

// interval 表示原视频中左闭右开的秒级区间。
type interval struct {
	Start *float64 `json:"start"`
	End   float64  `json:"end"`
}

// precheckRequest 使用原始规则分组区分预设与自定义的可扩展参数。
type precheckRequest struct {
	Inputs     []inputSpec       `json:"inputs"`
	Views      []viewSpec        `json:"views"`
	Intervals  []interval        `json:"interval_seconds"`
	Presets    []json.RawMessage `json:"preset_checks"`
	Custom     []json.RawMessage `json:"custom_checks"`
	Resolution string            `json:"media_resolution"`
}

// parseInput 检查跨输入引用，省略预设与显式空预设具有不同语义。
func parseInput(data json.RawMessage) (las.Sources, error) {
	var input precheckRequest
	if err := las.Decode(data, &input); err != nil {
		return las.Sources{}, err
	}
	switch input.Resolution {
	case "", "low", "medium", "high", "xhigh":
	default:
		return las.Sources{}, las.Invalid("media_resolution 档位无效")
	}
	media := las.Sources{NeedsArk: len(input.Custom) > 0}
	seen := map[string]bool{}
	videos := map[string]bool{}
	hasIMU := false
	counts := map[string]int{}
	for _, item := range input.Inputs {
		counts[item.Type]++
	}
	for _, item := range input.Inputs {
		id := item.Type
		if item.ID != nil {
			id = *item.ID
		} else if counts[item.Type] > 1 {
			return las.Sources{}, las.Invalid("同类输入超过一项时必须指定 id")
		}
		if strings.TrimSpace(id) == "" || seen[id] {
			return las.Sources{}, las.Invalid("输入 id 必须非空且唯一")
		}
		seen[id] = true
		switch item.Type {
		case "input_video":
			if item.Video == "" || item.IMU != "" || item.CSV != nil || item.Text != "" || !slices.Contains([]string{"", "video", "mcap"}, item.Format) {
				return las.Sources{}, las.Invalid("视频输入需要 video_uri，format 仅支持 video 或 mcap")
			}
			videos[id] = item.Format == "mcap"
			media.Addresses = append(media.Addresses, item.Video)
		case "input_imu":
			if item.IMU == "" || item.Video != "" || item.Text != "" || (item.Format != "" && item.Format != "csv") {
				return las.Sources{}, las.Invalid("IMU 输入需要 CSV 文件的 imu_uri")
			}
			hasIMU = true
			media.Addresses = append(media.Addresses, item.IMU)
		case "input_text":
			if strings.TrimSpace(item.Text) == "" || item.Format != "" || item.Video != "" || item.IMU != "" || item.CSV != nil || !media.NeedsArk {
				return las.Sources{}, las.Invalid("文本只可作为自定义检查的非空上下文")
			}
		default:
			return las.Sources{}, las.Invalid("inputs 中包含未知输入类型")
		}
	}
	if len(media.Addresses) == 0 || (input.Presets != nil && len(input.Presets) == 0 && !media.NeedsArk) {
		return las.Sources{}, las.Invalid("请提供视频或 IMU 输入，并至少选择一项检查")
	}
	if len(videos) == 0 && (len(input.Intervals) > 0 || len(input.Presets) != 1 || media.NeedsArk) {
		return las.Sources{}, las.Invalid("纯 IMU 输入须仅选择 imu_quality，不设置视频区间")
	}
	if !validIntervals(input.Intervals) {
		return las.Sources{}, las.Invalid("时间区间必须非负、结束晚于开始且互不重叠")
	}
	views, err := resolveViews(videos, input.Views)
	if err != nil {
		return las.Sources{}, err
	}
	if !validGroups(input.Presets, views, hasIMU, false) || !validGroups(input.Custom, views, hasIMU, true) {
		return las.Sources{}, las.Invalid("检查组、视角引用或规则无效，请核对输入类型和检查项")
	}
	return media, nil
}

// validIntervals 在校验副本中排序，不修改外发原文。
func validIntervals(items []interval) bool {
	for _, item := range items {
		if item.Start == nil || *item.Start < 0 || item.End <= *item.Start {
			return false
		}
	}
	sort.Slice(items, func(i, j int) bool {
		return *items[i].Start < *items[j].Start
	})
	for i, item := range items {
		if i > 0 && *item.Start < items[i-1].End {
			return false
		}
	}
	return true
}

// resolveViews 生成默认视角并检查 MCAP 引用、裁剪范围与重名。
func resolveViews(videos map[string]bool, views []viewSpec) (map[string]bool, error) {
	var only string
	for id := range videos {
		only = id
	}
	if len(views) == 0 {
		if len(videos) > 1 || videos[only] {
			return nil, las.Invalid("多视频或 MCAP 必须显式配置 views")
		}
		if len(videos) == 1 {
			return map[string]bool{only: false}, nil
		}
		return nil, nil
	}
	ids := make(map[string]bool)
	for i, view := range views {
		id := fmt.Sprintf("view_%d", i)
		if view.ID != nil {
			id = *view.ID
		}
		if view.Video == "" && len(videos) == 1 {
			view.Video = only
		}
		mcap, ok := videos[view.Video]
		if !ok || ids[id] || strings.TrimSpace(id) == "" || mcap != (strings.TrimSpace(view.Topic) != "") {
			return nil, las.Invalid("视角 id 不得重复，video 须引用已有视频，仅 MCAP 须指定 topic")
		}
		crop := view.Crop
		if crop != nil && (mcap || crop.X == nil || crop.Y == nil || *crop.X < 0 || *crop.Y < 0 || crop.Width <= 0 || crop.Height <= 0 || *crop.X+crop.Width > 1 || *crop.Y+crop.Height > 1) {
			return nil, las.Invalid("普通视频的裁剪区域须在画面范围内")
		}
		ids[id] = mcap
	}
	return ids, nil
}
