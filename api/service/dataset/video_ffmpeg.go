// 本文件调用本地 FFmpeg，从独立临时目录读取 MP4 并禁用网络及外部轨道。
package dataset

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const maxJPEGBytes = 2 << 20

// extractEpisodeFrames 按源 PTS 截取半开区间后再抽样；文件名是由复用器写入的 PTS。
func extractEpisodeFrames(ctx context.Context, body []byte, camera CameraSegment, stride int) ([]FrameEvidence, error) {
	const maxSecond = 86400
	if !finite(camera.From) || !finite(camera.To) || camera.From < 0 || camera.From >= camera.To || camera.To > maxSecond || stride < 1 {
		return nil, invalidVideo()
	}
	from := int64(math.Ceil(camera.From*microsPerSecond - 1e-7))
	to := int64(math.Ceil(camera.To*microsPerSecond - 1e-7))
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, domain.Problem("VIDEO_UNAVAILABLE", "camera_key", "服务端未安装 FFmpeg")
	}
	dir, err := os.MkdirTemp("", "pilas-video-")
	if err != nil {
		return nil, invalidVideo()
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "input.mp4")
	if err := os.WriteFile(source, body, 0600); err != nil {
		return nil, invalidVideo()
	}
	filter := fmt.Sprintf("settb=1/1000000,trim=start_pts=%d:end_pts=%d,select=not(mod(n\\,%d)),scale=640:640:force_original_aspect_ratio=decrease", from, to, stride)
	command := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-nostdin", "-loglevel", "error", "-xerror", "-copyts",
		"-max_alloc", "134217728", "-filter_threads", "1", "-threads", "1", "-max_pixels", "16777216",
		"-protocol_whitelist", "file", "-f", "mov", "-enable_drefs", "0", "-i", source,
		"-map", "0:V:0", "-an", "-sn", "-dn", "-vf", filter, "-fps_mode", "passthrough", "-enc_time_base", "1:1000000",
		"-frames:v", strconv.Itoa(maxEvidenceFrames), "-q:v", "4", "-threads", "1", "-f", "image2", "-frame_pts", "1", filepath.Join(dir, "%d.jpg"),
	)
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, invalidVideo()
	}
	return readFrameFiles(dir, from, to)
}

// readFrameFiles 复核每张图的源 PTS 并按数值排序，边界不明时不返回画面。
func readFrameFiles(dir string, from, to int64) ([]FrameEvidence, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.jpg"))
	if err != nil || len(paths) == 0 || len(paths) > maxEvidenceFrames {
		return nil, invalidVideo()
	}
	frames := make([]FrameEvidence, 0, len(paths))
	for _, path := range paths {
		pts, err := strconv.ParseInt(strings.TrimSuffix(filepath.Base(path), ".jpg"), 10, 64)
		if err != nil || pts < from || pts >= to {
			return nil, invalidVideo()
		}
		info, err := os.Stat(path)
		if err != nil || info.Size() <= 0 || info.Size() > maxJPEGBytes {
			return nil, invalidVideo()
		}
		image, err := os.ReadFile(path)
		if err != nil {
			return nil, invalidVideo()
		}
		frames = append(frames, FrameEvidence{MediaPTSUS: pts, JPEG: image})
	}
	slices.SortFunc(frames, func(left, right FrameEvidence) int {
		return int(left.MediaPTSUS - right.MediaPTSUS)
	})
	return frames, nil
}

// invalidVideo 隐藏对象、暂存目录和解码器的原始错误。
func invalidVideo() error {
	return domain.Problem("VIDEO_INVALID", "camera_key", "无法从该相机的 Episode 时间窗提取有效画面")
}
