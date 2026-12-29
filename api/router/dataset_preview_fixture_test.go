// 本文件加载视频预览使用的 LeRobot 夹具。
package router_test

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// loadPreviewRecording 将指定数据集目录装入测试存储授权根之下。
func loadPreviewRecording(t *testing.T, root string) *datasetStorage {
	t.Helper()
	fixture := &datasetStorage{bodies: map[string][]byte{}}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		key := "raw/episodes/" + filepath.ToSlash(name)
		fixture.bodies[key] = body
		fixture.objects = append(fixture.objects, storage.Object{Key: key, Hash: "source-fixture", Size: int64(len(body)), PutTime: 1})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return fixture
}

// assertEpisodeColor 解码每帧的角标；72 帧均须属于所选 Episode。
func assertEpisodeColor(t *testing.T, clip []byte, red bool) {
	t.Helper()
	// 角标只有 2×2 像素，与片段生成端一致，限制解码、滤镜和原始帧输出的并行度。
	command := exec.CommandContext(t.Context(), "ffmpeg",
		"-v", "error", "-filter_threads", "1", "-threads", "1", "-i", "pipe:0",
		"-an", "-vf", "crop=2:2:22:22", "-threads", "1",
		"-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1",
	)
	command.Stdin = bytes.NewReader(clip)
	pixels, err := command.Output()
	if err != nil || len(pixels) != 72*2*2*3 {
		t.Fatalf("每段只能包含本 Episode 的 72 帧，实际字节 %d：%v", len(pixels), err)
	}
	for index := 0; index < len(pixels); index += 3 {
		r, b := int(pixels[index]), int(pixels[index+2])
		if red && r-b < 90 || !red && b-r < 90 {
			t.Fatalf("第 %d 帧混入其他 Episode", index/12)
		}
	}
}
