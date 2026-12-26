// 本文件从固定输入读取相机画面，并将源时间映射到同一 Episode 的轨迹。
package dataset

import (
	"context"
	"math"
	"slices"
	"sort"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const (
	maxVideoBytes     = 128 << 20
	maxEvidenceFrames = 16
	microsPerSecond   = 1000000
)

// FrameEvidence 表示一张证据画面；时间是共享 MP4 的微秒，帧号从 Episode 内的零开始。
type FrameEvidence struct {
	MediaPTSUS int64  `json:"media_pts_us"`
	FrameIndex int    `json:"frame_index"`
	JPEG       []byte `json:"-"`
}

// VideoEvidence 记录获准来源和图像与轨迹的对应关系，不包含对象地址。
type VideoEvidence struct {
	Camera string          `json:"camera_key"`
	From   float64         `json:"from_seconds"`
	To     float64         `json:"to_seconds"`
	Frames []FrameEvidence `json:"frames"`
}

// ReadVideoEvidence 抽取整个 Episode 内的抽样画面；空相机键只在单机位时允许。
func (s *DatasetService) ReadVideoEvidence(ctx context.Context, snapshotID string, trajectory Trajectory, key string) (VideoEvidence, error) {
	input, err := s.episodeInput(ctx, snapshotID, trajectory.Sample.ID)
	if err != nil {
		return VideoEvidence{}, err
	}
	if input.sample.Revision != trajectory.Sample.Revision {
		return VideoEvidence{}, domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "轨迹与视频不属于同一修订")
	}
	return readVideoEvidence(ctx, s.storage, input, trajectory, key)
}

// readVideoEvidence 对已授权来源执行同一抽帧和对齐检查。
func readVideoEvidence(ctx context.Context, reader recordingEvidenceReader, input episodeInput, trajectory Trajectory, key string) (VideoEvidence, error) {
	cameras := input.sample.Episode.Cameras
	if key == "" && len(cameras) == 1 {
		key = cameras[0].Key
	}
	index := slices.IndexFunc(cameras, func(camera CameraSegment) bool {
		return camera.Key == key
	})
	source := slices.IndexFunc(input.sample.Source.Cameras, func(camera cameraSource) bool {
		return camera.Key == key
	})
	if index < 0 || source < 0 {
		return VideoEvidence{}, domain.Problem("INVALID_INPUT", "camera_key", "请选择该 Episode 中存在的相机键")
	}
	if !strictlyIncreasing(trajectory.Timestamps) {
		return VideoEvidence{}, alignmentError()
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	object := input.sample.Source.Cameras[source].Object
	body, err := reader.ReadSmall(read, input.account, input.location, object, maxVideoBytes)
	if err != nil {
		return VideoEvidence{}, err
	}
	camera := cameras[index]
	stride := max(1, (len(trajectory.Timestamps)+maxEvidenceFrames-1)/maxEvidenceFrames)
	frames, err := extractEpisodeFrames(read, body, camera, stride)
	if err != nil {
		return VideoEvidence{}, err
	}
	previous := -1
	for i := range frames {
		seconds := float64(frames[i].MediaPTSUS)/microsPerSecond - camera.From
		frame := nearestFrame(trajectory.Timestamps, seconds)
		if frame <= previous || math.Abs(trajectory.Timestamps[frame]-seconds) > 0.5/input.sample.Episode.FPS+1e-6 {
			return VideoEvidence{}, alignmentError()
		}
		frames[i].FrameIndex = frame
		previous = frame
	}
	if err := verifySample(read, reader, input.account, input.location, input.sample); err != nil {
		return VideoEvidence{}, err
	}
	return VideoEvidence{Camera: camera.Key, From: camera.From, To: camera.To, Frames: frames}, nil
}

// strictlyIncreasing 拒绝空轨迹和重复时间，避免为同一画面猜测轨迹行。
func strictlyIncreasing(timestamps []float64) bool {
	if len(timestamps) == 0 {
		return false
	}
	for i := 1; i < len(timestamps); i++ {
		if timestamps[i] <= timestamps[i-1] {
			return false
		}
	}
	return true
}

// nearestFrame 查找最靠近媒体局部时间的轨迹帧；等距时选前一帧。
func nearestFrame(timestamps []float64, seconds float64) int {
	index := sort.SearchFloat64s(timestamps, seconds)
	if index == len(timestamps) || (index > 0 && seconds-timestamps[index-1] <= timestamps[index]-seconds) {
		return index - 1
	}
	return index
}

// alignmentError 报告无法建立一对一证据映射，不擅自重采样。
func alignmentError() error {
	return domain.Problem("VIDEO_ALIGNMENT_FAILED", "camera_key", "视频画面无法对齐到 Episode 内的轨迹帧")
}
