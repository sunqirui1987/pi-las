// Package lerobot 将一次多通道采集按相对时钟对齐，生成独立的 LeRobot v3 数据集。
package lerobot

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/sunqirui1987/pi-las/api/domain"
)

var errSample = domain.Problem("INVALID_SAMPLE", "streams", "消息无法解码，或同一通道的轴、尺寸、数据类型在采集中发生变化")
var errLimit = domain.Problem("DATASET_LIMIT", "streams", "采集生成的帧数、维度或文件大小超出限制，请缩短录制")

// Sample 保存解码后的一个样本，时间由采集协议单独指定。
type Sample struct {
	Names   []string
	Values  []float64
	stamp   int64
	image   *picture
	encoded string
}

// Channel 沿用声明顺序，只有显式的动作通道写入 action。
type Channel struct {
	Units   []string
	Key     string
	Hz      float64
	Action  bool
	samples []Sample
}

// Add 在有序读片时固定观测结构，禁止用补零掩盖通道变化。
func (c *Channel) Add(stamp int64, s Sample) error {
	if len(c.samples) >= 1000000 {
		return errLimit
	}
	if s.image == nil && s.encoded == "" && (len(s.Values) == 0 || len(s.Names) != len(s.Values)) {
		return errSample
	}
	for _, v := range s.Values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return errSample
		}
	}
	if len(c.samples) == 0 {
		seen := make(map[string]bool, len(s.Names))
		for _, name := range s.Names {
			if name == "" || seen[name] {
				return domain.Problem("INVALID_SAMPLE", "streams", "同一路消息的轴名必须非空且唯一")
			}
			seen[name] = true
		}
	} else {
		first := c.samples[0]
		if !slices.Equal(first.Names, s.Names) || (s.image == nil) != (first.image == nil) || (s.encoded == "") != (first.encoded == "") || stamp <= c.samples[len(c.samples)-1].stamp {
			return errSample
		}
		if s.image != nil && (s.image.width != first.image.width || s.image.height != first.image.height) {
			return errSample
		}
		s.Names = first.Names
	}
	s.stamp = stamp
	c.samples = append(c.samples, s)
	return nil
}

// nearest 在统一帧时刻选择最近的真实消息，距离相同时取前一条。
func (c *Channel) nearest(t int64) Sample {
	i := sort.Search(len(c.samples), func(i int) bool { return c.samples[i].stamp >= t })
	if i > 0 && (i == len(c.samples) || t-c.samples[i-1].stamp <= c.samples[i].stamp-t) {
		i--
	}
	return c.samples[i]
}

// feature 与 LeRobot 的 info.json 中的列声明对应。
type feature struct {
	Units []string   `json:"pi_las_units,omitempty"`
	Dtype string     `json:"dtype"`
	Shape []int      `json:"shape"`
	Names []string   `json:"names"`
	Video *videoInfo `json:"info,omitempty"`
}

// videoInfo 描述编码后的文件实际像素和帧率。
type videoInfo struct {
	Height   int    `json:"video.height"`
	Width    int    `json:"video.width"`
	Codec    string `json:"video.codec"`
	Format   string `json:"video.pix_fmt"`
	FPS      int    `json:"video.fps"`
	Channels int    `json:"video.channels"`
	Depth    bool   `json:"is_depth_map"`
	Audio    bool   `json:"has_audio"`
}

// episode 将原始时间戳转换成从零开始的固定频率时间轴。
type episode struct {
	fps, frames int
	start       int64
	channels    []*Channel
	decisions   []int64
	stats       map[string][]moment
	features    map[string]feature
}

// timeAt 返回第 i 帧在采集器时钟上的纳秒数。
func (e *episode) timeAt(i int) int64 {
	return e.start + int64(i)*1000000000/int64(e.fps)
}

// sampleAt 有控制指令时，反馈与画面最多取到本帧最早的实际指令时刻。
func (e *episode) sampleAt(c *Channel, frame int) Sample {
	if len(e.decisions) == 0 || c.Action {
		return c.nearest(e.timeAt(frame))
	}
	t := e.decisions[frame]
	i := sort.Search(len(c.samples), func(i int) bool { return c.samples[i].stamp > t })
	return c.samples[i-1]
}

// limitNS 将本路两个标称周期向上取整到纳秒，校验和诊断使用同一阈值。
func (c *Channel) limitNS() float64 {
	return math.Ceil(2e9 / c.Hz)
}

// stale 判断实际间隔是否超限，边界上的样本仍可用。
func (c *Channel) stale(delta int64) bool {
	return float64(delta) > c.limitNS()
}

// gap 只报告通道序号与相对时间，不将现场名称或消息正文写入日志。
func (c *Channel) gap(number int, from, to int64) error {
	detail := fmt.Sprintf("第 %d 路在录制第 %.3f 至 %.3f 秒缺少连续采样，间隔 %.6f 毫秒，超过 %g Hz 允许的两个周期（%.6f 毫秒）。请检查实际频率、发布负载和时钟。",
		number,
		float64(from)/1e9,
		float64(to)/1e9,
		float64(to-from)/1e6,
		c.Hz,
		c.limitNS()/1e6,
	)
	return domain.Problem("INVALID_SAMPLE", "streams", detail)
}

// checkCoverage 在取交集和重采样前检查整个指令区间，忽略预热和停机后的间隔。
func (c *Channel) checkCoverage(number int, start, end int64) error {
	if c.stale(c.samples[0].stamp - start) {
		return c.gap(number, start, c.samples[0].stamp)
	}
	last := c.samples[len(c.samples)-1].stamp
	if c.stale(end - last) {
		return c.gap(number, last, end)
	}
	prev := start
	for i := range c.samples {
		stamp := c.samples[i].stamp
		if stamp <= start {
			continue
		}
		if stamp > end {
			break
		}
		if c.stale(stamp - prev) {
			return c.gap(number, prev, stamp)
		}
		prev = stamp
	}
	if c.stale(end - prev) {
		return c.gap(number, prev, end)
	}
	return nil
}

// pairCommands 先定位各路指令，再按同一决策时刻回查观测，避免未来信息泄漏。
func (e *episode) pairCommands() error {
	start, end := int64(math.MaxInt64), int64(-1)
	for _, c := range e.channels {
		if c.Action {
			start = min(start, c.samples[0].stamp)
			end = max(end, c.samples[len(c.samples)-1].stamp)
		}
	}
	if end < start {
		// 纯观测也不能跨长时间中断复制最近样本。
		for i, c := range e.channels {
			if err := c.checkCoverage(i+1, e.start, e.timeAt(e.frames-1)); err != nil {
				return err
			}
		}
		return nil
	}
	e.decisions = make([]int64, e.frames)
	for i, c := range e.channels {
		if err := c.checkCoverage(i+1, start, end); err != nil {
			return err
		}
		e.features["pi_las.time_ns."+c.Key] = feature{Dtype: "int64", Shape: []int{1}}
	}
	for frame := range e.frames {
		decision := int64(math.MaxInt64)
		for _, c := range e.channels {
			if c.Action {
				decision = min(decision, c.nearest(e.timeAt(frame)).stamp)
			}
		}
		e.decisions[frame] = decision
		for i, c := range e.channels {
			if !c.Action && c.samples[0].stamp > decision {
				return domain.Problem("INVALID_SAMPLE", "streams", "指令前缺少观测，请先启动相机和状态采集，再发送控制指令")
			}
			// 超过两个标称周期没有新数据时，不能用旧值掩盖采集中断。
			target := decision
			if c.Action {
				target = e.timeAt(frame)
			}
			stamp := e.sampleAt(c, frame).stamp
			if c.stale(max(stamp, target) - min(stamp, target)) {
				return c.gap(i+1, min(stamp, target), max(stamp, target))
			}
		}
	}
	return nil
}

// column 将同一语义的向量拼接，图像和自定义消息按通道分列。
func (c *Channel) column() string {
	switch {
	case c.samples[0].image != nil:
		return "observation.images." + c.Key
	case c.samples[0].encoded != "":
		return "observation.cdr." + c.Key
	case c.Action:
		return "action"
	default:
		return "observation.state"
	}
}

// align 优先以最慢相机为时钟，无相机用最高标称采样率。不同通道必须有共同的录制时刻。
func align(channels []*Channel) (*episode, error) {
	e := &episode{channels: channels, features: make(map[string]feature), stats: make(map[string][]moment)}
	end := int64(math.MaxInt64)
	hz, cameraHz := 0.0, 0.0
	for _, c := range channels {
		if len(c.samples) == 0 {
			return nil, errSample
		}
		first := c.samples[0]
		e.start = max(e.start, first.stamp)
		end = min(end, c.samples[len(c.samples)-1].stamp)
		hz = max(hz, c.Hz)
		if first.image != nil && (cameraHz == 0 || c.Hz < cameraHz) {
			cameraHz = c.Hz
		}
	}
	// 略去没有完整观测的开头，让首帧对准第一组可用指令。
	firstObservation := e.start
	for _, c := range channels {
		if !c.Action {
			continue
		}
		i := sort.Search(len(c.samples), func(i int) bool { return c.samples[i].stamp >= firstObservation })
		if i == len(c.samples) {
			return nil, errSample
		}
		e.start = max(e.start, c.samples[i].stamp)
	}
	if cameraHz > 0 {
		hz = cameraHz
	}
	e.fps = max(1, min(1000, int(math.Round(hz))))
	if end < e.start {
		return nil, domain.Problem("INVALID_SAMPLE", "streams", "采集通道没有共同的时间区间")
	}
	e.frames = 1 + max(0, int(math.Round(float64(end-e.start)*float64(e.fps)/1e9)))
	if e.frames > 100000 || e.start > math.MaxInt64-100000000000000 {
		return nil, errLimit
	}
	for _, key := range []string{"index", "frame_index", "task_index", "episode_index"} {
		e.features[key] = feature{Dtype: "int64", Shape: []int{1}}
	}
	e.features["timestamp"] = feature{Dtype: "float32", Shape: []int{1}}
	var pixelBytes, values int64
	for _, c := range channels {
		key := c.column()
		first := c.samples[0]
		switch {
		case first.image != nil:
			p := first.image
			pixelBytes += int64(p.width) * int64(p.height) * 3 * int64(e.frames)
			meta := &videoInfo{
				Height:   p.height,
				Width:    p.width,
				Channels: 3,
				FPS:      e.fps,
				Codec:    "h264",
				Format:   p.pixelFormat(),
			}
			e.features[key] = feature{
				Dtype: "video",
				Shape: []int{p.height, p.width, 3},
				Names: []string{"height", "width", "channels"},
				Video: meta,
			}
		case first.encoded != "":
			e.features[key] = feature{Dtype: "string", Shape: []int{1}}
		default:
			f := e.features[key]
			f.Dtype = "float32"
			if len(c.Units) > 0 && len(c.Units) != len(first.Names) {
				return nil, errSample
			}
			// 混合数值与 CDR 通道时，未声明单位的轴保留空位。
			if len(c.Units) > 0 {
				if len(f.Units) == 0 {
					f.Units = make([]string, len(f.Names))
				}
				f.Units = append(f.Units, c.Units...)
			} else if len(f.Units) > 0 {
				f.Units = append(f.Units, make([]string, len(first.Names))...)
			}
			for _, name := range first.Names {
				f.Names = append(f.Names, c.Key+"."+name)
			}
			f.Shape = []int{len(f.Names)}
			if len(f.Names) > 4096 {
				return nil, errLimit
			}
			values += int64(e.frames) * int64(len(first.Names))
			e.features[key] = f
		}
	}
	if pixelBytes > 4<<30 || values > 16000000 {
		return nil, errLimit
	}
	if err := e.pairCommands(); err != nil {
		return nil, err
	}
	return e, nil
}

// Build 仅在所有文件均成功时返回完整目录，调用方负责原子发布。
func Build(ctx context.Context, device, task string, channels []*Channel) (map[string][]byte, error) {
	e, err := align(channels)
	if err != nil {
		return nil, err
	}
	files := make(map[string][]byte)
	videoBytes := 0
	var videoPath *string
	for _, c := range channels {
		if c.samples[0].image == nil {
			continue
		}
		path := "videos/{video_key}/chunk-{chunk_index:03d}/file-{file_index:03d}.mp4"
		videoPath = &path
		video, err := e.encodeVideo(ctx, c)
		if err != nil {
			return nil, err
		}
		videoBytes += len(video)
		if videoBytes > 256<<20 {
			return nil, errLimit
		}
		files["videos/"+c.column()+"/chunk-000/file-000.mp4"] = video
	}
	if err := e.tables(ctx, task, files); err != nil {
		return nil, err
	}
	files["meta/stats.json"], err = e.statsJSON()
	if err != nil {
		return nil, err
	}
	files["meta/info.json"], err = json.MarshalIndent(struct {
		Version   string             `json:"codebase_version"`
		Robot     string             `json:"robot_type"`
		Episodes  int                `json:"total_episodes"`
		Frames    int                `json:"total_frames"`
		Tasks     int                `json:"total_tasks"`
		ChunkSize int                `json:"chunks_size"`
		DataSize  int                `json:"data_files_size_in_mb"`
		VideoSize int                `json:"video_files_size_in_mb"`
		FPS       int                `json:"fps"`
		Splits    map[string]string  `json:"splits"`
		DataPath  string             `json:"data_path"`
		VideoPath *string            `json:"video_path"`
		Features  map[string]feature `json:"features"`
	}{
		Version:   "v3.0",
		Robot:     device,
		Episodes:  1,
		Frames:    e.frames,
		Tasks:     1,
		ChunkSize: 1000,
		DataSize:  100,
		VideoSize: 200,
		FPS:       e.fps,
		Splits:    map[string]string{"train": "0:1"},
		DataPath:  "data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet",
		VideoPath: videoPath,
		Features:  e.features,
	}, "", "  ")
	return files, err
}

// actionTypes 只允许已知数值布局作为控制指令，不能把图像或不透明消息标为动作。
var actionTypes = []string{
	"sensor_msgs/msg/JointState",
	"geometry_msgs/msg/Twist",
	"geometry_msgs/msg/PoseStamped",
	"geometry_msgs/msg/WrenchStamped",
	"std_msgs/msg/Float32",
	"std_msgs/msg/Float64",
}

// IsControlMessage 对实时采集与容器转换使用同一份数值命令类型定义。
func IsControlMessage(kind string) bool {
	return slices.Contains(actionTypes, kind)
}

// ControlMessages 返回控制消息类型的副本，避免接收器选项改动协议定义。
func ControlMessages() []string {
	return slices.Clone(actionTypes)
}
