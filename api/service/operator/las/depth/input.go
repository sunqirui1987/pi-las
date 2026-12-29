// 本文件校验深度估计模板和媒体组合，保持双目标定与高级参数的原始精度。
package depth

import (
	"encoding/json"
	"slices"

	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// depthOptions 提取可本地判定的字段，供应商负责校验高级参数和标定几何。
type depthOptions struct {
	Mode          *string `json:"depth_mode"`
	Quality       *string `json:"quality"`
	Start         int     `json:"start_frame"`
	End           *int    `json:"end_frame"`
	Interval      *int    `json:"frame_interval"`
	Visualization bool    `json:"include_visualization"`
	Confidence    bool    `json:"include_confidence"`
	Resolution    string  `json:"output_resolution"`
}

// parseInput 区分单个地址和分离双目的数组，即便数组只有一项也不能作单目输入。
func parseInput(data json.RawMessage) (las.Sources, error) {
	var input struct {
		Camera   string          `json:"camera_type"`
		Video    json.RawMessage `json:"video_url"`
		Template struct {
			ID     string          `json:"id"`
			Params json.RawMessage `json:"paras"`
		} `json:"template"`
		Output *string `json:"output_tos_path"`
	}
	if err := las.Decode(data, &input); err != nil {
		return las.Sources{}, err
	}
	if input.Output != nil && !las.TOSAddress(*input.Output, true) {
		return las.Sources{}, las.Invalid("output_tos_path 必须是可写的 TOS 目录")
	}
	var address string
	single := json.Unmarshal(input.Video, &address) == nil
	addresses := []string{address}
	switch input.Template.ID {
	case "depth", "depth_intrinsics":
		if input.Camera != "monocular" || !single {
			return las.Sources{}, las.Invalid("单目模板需要 monocular 和一个视频地址")
		}
		var options depthOptions
		if input.Template.Params != nil {
			if err := las.Decode(input.Template.Params, &options); err != nil {
				return las.Sources{}, err
			}
		}
		if !options.validFrames() || !slices.Contains([]string{"", "source", "480p", "720p", "1080p"}, options.Resolution) {
			return las.Sources{}, las.Invalid("请检查起止帧、采样间隔、选中帧数和输出分辨率")
		}
		if options.Mode != nil && *options.Mode != "relative" && *options.Mode != "metric" {
			return las.Sources{}, las.Invalid("单目 depth_mode 仅支持 relative 或 metric")
		}
		if options.Quality != nil && *options.Quality != "standard" && *options.Quality != "high" {
			return las.Sources{}, las.Invalid("单目 quality 仅支持 standard 或 high")
		}
	case "stereo_standard":
		packed, err := stereoOptions(input.Template.Params)
		if err != nil {
			return las.Sources{}, err
		}
		if input.Camera != "stereo" || single != packed {
			return las.Sources{}, las.Invalid("双目模板需要 stereo，单个拼接视频须设置 video_layout.mode 为 packed")
		}
		if !packed && (json.Unmarshal(input.Video, &addresses) != nil || len(addresses) != 2) {
			return las.Sources{}, las.Invalid("分离双目必须依次填写左、右两个视频地址")
		}
	default:
		return las.Sources{}, las.Invalid("请指定 depth、depth_intrinsics 或 stereo_standard 模板")
	}
	return las.Sources{Addresses: addresses}, nil
}

// validFrames 按左闭右开的源帧区间计算采样数量，未知源长度由 LAS 核对。
func (p depthOptions) validFrames() bool {
	const sourceLimit = 216000
	if p.Start < 0 || p.Start >= sourceLimit || (p.Interval != nil && *p.Interval < 1) {
		return false
	}
	if p.End == nil {
		return true
	}
	if *p.End <= p.Start || *p.End > sourceLimit {
		return false
	}
	interval := 1
	if p.Interval != nil {
		interval = *p.Interval
	}
	return 1+(*p.End-p.Start-1)/interval <= 18000
}
