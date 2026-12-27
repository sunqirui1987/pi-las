// 本文件只从固定数据包派生视频，绝不把共享 MP4 或相邻 Episode 整包外发。
package dataset

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const maxClipBytes = 12 << 20
const maxClipSeconds = 120

// CaptionCamera 校验指定机位，缺省依次选头部、正面或唯一机位，不猜测其他多机位。
func (r *BundleEvidenceReader) CaptionCamera(sampleID, key string) (CameraSegment, error) {
	input, ok := r.inputs[sampleID]
	if !ok {
		return CameraSegment{}, domain.Problem("NO_READABLE_SAMPLE", "sample_id", "数据包缺少固定 Episode")
	}
	cameras := input.sample.Episode.Cameras
	if key == "" && len(cameras) == 1 {
		key = cameras[0].Key
	}
	if key == "" {
		for _, preferred := range []string{"observation.images.head_cam_h", "head_cam_h", "observation.images.front"} {
			if slices.ContainsFunc(cameras, func(camera CameraSegment) bool { return camera.Key == preferred }) {
				key = preferred
				break
			}
		}
	}
	for _, camera := range cameras {
		if camera.Key == key {
			if err := validateClipWindow(camera); err != nil {
				return CameraSegment{}, err
			}
			return camera, nil
		}
	}
	return CameraSegment{}, domain.Problem("INVALID_INPUT", "camera_key", "该 Episode 没有可用的默认相机，请在节点指定存在的相机键")
}

// validateClipWindow 校验以秒计的半开区间，预览与算子都不截断超长视频。
func validateClipWindow(camera CameraSegment) error {
	const maxSourceSeconds = 24 * 60 * 60
	if !finite(camera.From) || !finite(camera.To) || camera.From < 0 || camera.To <= camera.From || camera.To > maxSourceSeconds {
		return invalidVideo()
	}
	if camera.To-camera.From > maxClipSeconds {
		return domain.Problem("VIDEO_TOO_LONG", "camera_key", "单个 Episode 的相机片段不能超过 120 秒")
	}
	return nil
}

// CaptionClip 只读取当前相机的固定对象，解码切片后重新编码为无音轨 MP4。
func (r *BundleEvidenceReader) CaptionClip(ctx context.Context, sampleID string, camera CameraSegment) ([]byte, error) {
	input := r.inputs[sampleID]
	if !slices.Contains(input.sample.Episode.Cameras, camera) {
		return nil, invalidVideo()
	}
	for _, source := range input.sample.Source.Cameras {
		if source.Key != camera.Key {
			continue
		}
		body, err := r.reader.ReadSmall(ctx, input.account, input.location, source.Object, MaxBundleBytes)
		if err != nil {
			return nil, err
		}
		return extractEpisodeClip(ctx, body, camera)
	}
	return nil, invalidVideo()
}

// extractEpisodeClip 在源 PTS 的半开区间内解码，去掉音频、数据、字幕和源元数据。
func extractEpisodeClip(ctx context.Context, body []byte, camera CameraSegment) ([]byte, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, domain.Problem("VIDEO_UNAVAILABLE", "camera_key", "服务端未安装 FFmpeg")
	}
	dir, err := os.MkdirTemp("", "pilas-episode-")
	if err != nil {
		return nil, invalidVideo()
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "input.mp4")
	output := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(source, body, 0600); err != nil {
		return nil, invalidVideo()
	}
	from := int64(math.Ceil(camera.From*microsPerSecond - 1e-7))
	to := int64(math.Ceil(camera.To*microsPerSecond - 1e-7))
	filter := fmt.Sprintf("settb=1/1000000,trim=start_pts=%d:end_pts=%d,setpts=PTS-STARTPTS,scale=w='min(iw,640)':h='min(ih,640)':force_original_aspect_ratio=decrease:force_divisible_by=2", from, to)
	command := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-nostdin", "-loglevel", "error", "-xerror", "-abort_on", "empty_output_stream", "-copyts",
		"-max_alloc", "134217728", "-filter_threads", "1", "-threads", "1", "-max_pixels", "16777216",
		"-protocol_whitelist", "file", "-f", "mov", "-enable_drefs", "0", "-i", source,
		"-map", "0:V:0", "-an", "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1", "-vf", filter,
		"-fps_mode", "passthrough", "-c:v", "libx264", "-preset", "veryfast", "-crf", "24", "-maxrate", "750k", "-bufsize", "1500k",
		"-threads", "1", "-pix_fmt", "yuv420p", "-movflags", "+faststart", output,
	)
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, invalidVideo()
	}
	info, err := os.Stat(output)
	if err != nil || info.Size() <= 0 {
		return nil, invalidVideo()
	}
	if info.Size() > maxClipBytes {
		return nil, domain.Problem("VIDEO_TOO_LARGE", "camera_key", "Episode 视频片段超过 12 MiB")
	}
	clip, err := os.ReadFile(output)
	if err != nil {
		return nil, invalidVideo()
	}
	return clip, nil
}
