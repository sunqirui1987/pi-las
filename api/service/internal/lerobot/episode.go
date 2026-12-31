// Package lerobot 将一次多通道采集按相对时钟对齐，生成独立的 LeRobot v3 数据集。
package lerobot

import (
	"context"
	"encoding/json"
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
	if len(c.samples) > 0 {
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
	Depth    bool   `json:"video.is_depth_map"`
	Audio    bool   `json:"has_audio"`
}

// episode 将原始时间戳转换成从零开始的固定频率时间轴。
type episode struct {
	fps, frames int
	start       int64
	channels    []*Channel
	stats       map[string][]moment
	features    map[string]feature
}

// timeAt 返回第 i 帧在采集器时钟上的纳秒数。
func (e *episode) timeAt(i int) int64 {
	return e.start + int64(i)*1000000000/int64(e.fps)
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

// align 优先以最慢相机为时钟，无相机用最高标称采样率。允许同帧内的少量接收偏移。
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
	if cameraHz > 0 {
		hz = cameraHz
	}
	e.fps = max(1, min(1000, int(math.Round(hz))))
	if end-e.start < -1000000000/int64(e.fps) {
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
