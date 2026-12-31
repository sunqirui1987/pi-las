// Package media 从共享视频中提取限定时间窗的预览片段。
package media

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
)

const (
	// maxClipBytes 限制返回给浏览器的片段大小。
	maxClipBytes = 12 << 20
	// maxClipSeconds 限制 Episode 允许预览的时间窗。
	maxClipSeconds = 120
	// microsPerSecond 用于将索引中的秒转换为 FFmpeg 的 PTS 刻度。
	microsPerSecond = 1000000
)

// ValidateClipWindow 校验以秒计的半开区间，预览不截断超长视频。
func ValidateClipWindow(camera lerobot.CameraSegment) error {
	const maxSourceSeconds = 24 * 60 * 60
	if math.IsNaN(camera.From) || math.IsNaN(camera.To) || camera.From < 0 || camera.To <= camera.From || camera.To > maxSourceSeconds {
		return InvalidVideo()
	}
	if camera.To-camera.From > maxClipSeconds {
		return domain.Problem("VIDEO_TOO_LONG", "camera_key", "单个 Episode 的相机片段不能超过 120 秒")
	}
	return nil
}

// ExtractEpisodeClip 在源 PTS 的半开区间内解码，去掉音频、数据、字幕和源元数据。
func ExtractEpisodeClip(ctx context.Context, body []byte, camera lerobot.CameraSegment) ([]byte, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, ffmpegUnavailable(err)
	}
	dir, err := os.MkdirTemp("", "pilas-episode-")
	if err != nil {
		return nil, mediaFileError("create_clip_workspace", err)
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "input.mp4")
	output := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(source, body, 0600); err != nil {
		return nil, mediaFileError("stage_clip_input", err)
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
		// 输出从零开始，不使用 B 帧重排和 MP4 编辑列表，避免微秒舍入把末帧标为丢弃。
		"-threads", "1", "-pix_fmt", "yuv420p", "-bf", "0", "-use_editlist", "0",
		"-movflags", "+faststart", output,
	)
	if err := command.Run(); err != nil {
		return nil, mediaProcessError(ctx, "extract_clip", err)
	}
	info, err := os.Stat(output)
	if err != nil {
		return nil, mediaFileError("stat_extracted_clip", err)
	}
	if info.Size() <= 0 {
		return nil, InvalidVideo()
	}
	if info.Size() > maxClipBytes {
		return nil, domain.Problem("VIDEO_TOO_LARGE", "camera_key", "Episode 视频片段超过 12 MiB")
	}
	clip, err := os.ReadFile(output)
	if err != nil {
		return nil, mediaFileError("read_extracted_clip", err)
	}
	return clip, nil
}

// ffmpegUnavailable 区分 PATH 未安装和执行权限问题，保留原有界面提示。
func ffmpegUnavailable(err error) error {
	problem := domain.Problem("VIDEO_UNAVAILABLE", "camera_key", "服务端未安装 FFmpeg")
	return logging.Diagnose(problem, logging.ProcessFailure("ffmpeg", "find_executable", err))
}

// mediaProcessError 记录退出状态或取消，禁止收集 FFmpeg 的参数或 stderr。
func mediaProcessError(ctx context.Context, operation string, err error) error {
	result := InvalidVideo()
	if contextErr := ctx.Err(); contextErr != nil {
		result = contextErr
		err = contextErr
	}
	return logging.Diagnose(result, logging.ProcessFailure("ffmpeg", operation, err))
}

// mediaFileError 记录暂存阶段的 I/O 类别，不写入路径或媒体数据。
func mediaFileError(operation string, err error) error {
	return logging.Diagnose(InvalidVideo(), logging.Failure{Component: "ffmpeg", Operation: operation, Reason: logging.FileReason(err)})
}

// InvalidVideo 隐藏对象、暂存目录和解码器的原始错误。
func InvalidVideo() error {
	return domain.Problem("VIDEO_INVALID", "camera_key", "无法从该相机的 Episode 时间窗提取有效画面")
}
