// 本文件用实际 MP4 核对共享分片的 Episode 半开边界。
package dataset

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestExtractSharedVideo 以颜色和源 PTS 同时验证不能混入相邻 Episode。
func TestExtractSharedVideo(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("需要 FFmpeg 验证真实 MP4")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	file := filepath.Join(t.TempDir(), "shared.mp4")
	command := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=red:size=48x48:rate=4:duration=1",
		"-f", "lavfi", "-i", "color=blue:size=48x48:rate=4:duration=1",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0", "-c:v", "mpeg4", file,
	)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("创建 MP4 夹具失败：%v %s", err, output)
	}
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	frames, err := extractEpisodeFrames(ctx, body, CameraSegment{From: 1, To: 1.75}, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{1000000, 1250000, 1500000}
	if len(frames) != len(want) {
		t.Fatalf("证据数 = %d，预期 %d", len(frames), len(want))
	}
	for index, frame := range frames {
		if frame.MediaPTSUS != want[index] {
			t.Fatalf("源 PTS = %d，预期 %d", frame.MediaPTSUS, want[index])
		}
		picture, err := jpeg.Decode(bytes.NewReader(frame.JPEG))
		if err != nil {
			t.Fatal(err)
		}
		red, _, blue, _ := picture.At(20, 20).RGBA()
		if blue <= red {
			t.Fatal("第二条 Episode 混入非蓝色画面")
		}
	}
	if _, err := extractEpisodeFrames(ctx, body, CameraSegment{From: 2, To: 3}, 1); err == nil {
		t.Fatal("没有源画面的时间窗不应返回证据")
	}
}
