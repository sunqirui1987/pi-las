// 本文件核对 LAS 签名前的样例索引、指纹和时间范围。
package dataset

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestSampleVideo 只允许指定正面机位的完整公开样例，拒绝共享视频切片和同名替换文件。
func TestSampleVideo(t *testing.T) {
	camera := lerobot.CameraSegment{
		Key: storage.SampleFrontCamera,
		To:  8,
		Object: storage.Object{
			Key:  "test_data/clips/so101-d3v1-pen-cup-clip/videos/observation.images.front/chunk-000/file-000.mp4",
			Size: 1859474,
			Hash: "FpflIlOO3Ps2QR-q9VKdeA-yxVO2",
		},
	}
	var sample PreviewSample
	sample.Episode.Cameras = []lerobot.CameraSegment{camera}
	if obj, err := SampleVideo(sample, camera.Key); err != nil || obj != camera.Object {
		t.Fatal("拒绝了已发布的完整短片")
	}
	if _, err := SampleVideo(sample, "wrist"); err == nil {
		t.Fatal("错误机位不应通过")
	}
	sample.Episode.Cameras[0].From = 1
	if _, err := SampleVideo(sample, camera.Key); err == nil {
		t.Fatal("错误时间窗不应通过")
	}
	sample.Episode.Cameras[0] = camera
	sample.Episode.Cameras[0].Object.Hash = "other"
	if _, err := SampleVideo(sample, camera.Key); err == nil {
		t.Fatal("同名不同内容不应通过")
	}
}
