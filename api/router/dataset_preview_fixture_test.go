// 本文件在内存中编码、解码双色视频，检查共享视频分片的裁剪边界。
package router_test

import (
	"bytes"
	"fmt"
	"os/exec"
	"testing"
)

const episodeSeconds = 2
const episodeFrames = episodeSeconds * recordingFPS

// newVideoStorage 生成红、蓝两段连续画面，防止按关键帧切片时混入相邻录制。
func newVideoStorage(t *testing.T) *datasetStorage {
	t.Helper()
	return videoRecording(t, episodeSeconds)
}

// videoRecording 按指定秒数构造两个可分窗的独立 Episode。
func videoRecording(t *testing.T, seconds int) *datasetStorage {
	t.Helper()
	source := fmt.Sprintf("color=red:s=32x32:r=%d:d=%d[r];color=blue:s=32x32:r=%d:d=%d[b];[r][b]concat=n=2:v=1:a=0",
		recordingFPS, seconds, recordingFPS, seconds)
	command := exec.CommandContext(t.Context(), "ffmpeg",
		"-v", "error", "-f", "lavfi", "-i", source,
		"-c:v", "libx264", "-threads", "1", "-bf", "0", "-sc_threshold", "0",
		"-movflags", "+frag_keyframe+empty_moov", "-f", "mp4", "pipe:1",
	)
	var diagnostic bytes.Buffer
	command.Stderr = &diagnostic
	video, err := command.Output()
	if err != nil {
		t.Fatalf("生成双色视频失败：%v %s", err, diagnostic.String())
	}
	return singleCameraStorage(t, []int{seconds * recordingFPS, seconds * recordingFPS}, video)
}

// assertEpisodeColor 逐帧检查颜色和总帧数，确保每段只包含对应的 Episode。
func assertEpisodeColor(t *testing.T, clip []byte, red bool) {
	t.Helper()
	assertClipColor(t, clip, red, episodeFrames)
}

// assertClipColor 检查逐帧内容及窗口对应的精确帧数。
func assertClipColor(t *testing.T, clip []byte, red bool, frames int) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "ffmpeg",
		"-v", "error", "-filter_threads", "1", "-threads", "1", "-i", "pipe:0",
		"-an", "-vf", "scale=1:1", "-threads", "1",
		"-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1",
	)
	command.Stdin = bytes.NewReader(clip)
	pixels, err := command.Output()
	if err != nil || len(pixels) != frames*3 {
		t.Fatalf("应有 %d 帧，实际字节 %d：%v", frames, len(pixels), err)
	}
	for index := 0; index < len(pixels); index += 3 {
		r, b := int(pixels[index]), int(pixels[index+2])
		if red && r-b < 90 || !red && b-r < 90 {
			t.Fatalf("第 %d 帧混入其他 Episode", index/3)
		}
	}
}
