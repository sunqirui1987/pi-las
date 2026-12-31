// 本文件验证后台视频裁剪与交互预览共用解码名额，等待不会造成重复派发。
package dataset

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/media"
)

// busyVideoService 占满全部名额，模拟已有两条工作流同时裁剪。
func busyVideoService(t *testing.T) *DatasetService {
	t.Helper()
	service := NewDatasetService(nil, nil, nil, nil)
	for range parallelPreviewVideos {
		if err := service.acquireVideoSlot(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	return service
}

// TestVideoSlotContention 后台请求等到释放才继续，控制台预览立即报告繁忙。
func TestVideoSlotContention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := busyVideoService(t)
		var problem *domain.Error
		err := service.acquireVideoSlot(t.Context(), false)
		if !errors.As(err, &problem) || problem.Code != "VIDEO_BUSY" {
			t.Fatal("预览应立即返回忙碌状态")
		}
		var logs bytes.Buffer
		ctx := logging.WithLogger(t.Context(), logging.New(&logs).With("task_id", "task_fixture"))
		result := make(chan error, 1)
		go func() {
			result <- service.acquireVideoSlot(ctx, true)
		}()
		synctest.Wait()
		if len(result) != 0 || !strings.Contains(logs.String(), "workflow.clip_waiting") || !strings.Contains(logs.String(), "task_fixture") {
			t.Fatal("后台应等待名额并关联原任务")
		}
		<-service.videoSlots
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if len(service.videoSlots) != parallelPreviewVideos {
			t.Fatal("后台没有占用刚释放的名额")
		}
	})
}

// TestVideoSlotDeadline 等待中取消或超时均归还控制权，不影响其他任务持有的名额。
func TestVideoSlotDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := busyVideoService(t)
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() {
			result <- service.acquireVideoSlot(ctx, true)
		}()
		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatal("取消应终止等待")
		}
		deadline, stop := context.WithTimeout(t.Context(), readTimeout)
		defer stop()
		start := time.Now()
		if err := service.acquireVideoSlot(deadline, true); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("等待不应超出读取预算")
		}
		if time.Since(start) != readTimeout || len(service.videoSlots) != parallelPreviewVideos {
			t.Fatal("等待改变了预算或其他任务持有的名额")
		}
	})
}

// TestWindowDecodedFrames 检查解码后的可见帧。只数 MP4 包无法发现编辑列表引起的末帧丢失。
func TestWindowDecodedFrames(t *testing.T) {
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip("需要视频工具 " + name)
		}
	}
	source, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi",
		"-i", "color=size=32x32:rate=30:duration=16", "-c:v", "libx264",
		"-movflags", "frag_keyframe+empty_moov", "-bf", "0", "-f", "mp4", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	bounds := []float64{0, 106.9 / 14, 2 * 106.9 / 14, 16}
	total := 0
	for i, end := range bounds[1:] {
		clip, err := media.ExtractEpisodeClip(t.Context(), source, lerobot.CameraSegment{From: bounds[i], To: end})
		if err != nil {
			t.Fatal(err)
		}
		command := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-count_frames", "-show_entries", "stream=nb_read_frames", "-of", "csv=p=0", "pipe:0")
		command.Stdin = bytes.NewReader(clip)
		raw, err := command.Output()
		if err != nil {
			t.Fatal(err)
		}
		frames, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		total += frames
	}
	if total != 480 {
		t.Fatalf("三段共解码 %d 帧，应为 480 帧", total)
	}
}
