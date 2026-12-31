// 本文件限定允许按整对象提供给 LAS 的公开 SO-101 短片，禁止把普通录制分片当作单条视频。
package storage

import "strings"

// SampleFrontCamera 是公开短片中与原片完整时长一致的正面机位。
const SampleFrontCamera = "observation.images.front"

// SampleFolder 对已指向样例目录的授权根不再重复追加 test_data。
func SampleFolder(root Location) Location {
	if root.Prefix != SamplePrefix && !strings.HasSuffix(root.Prefix, "/"+SamplePrefix) {
		root.Prefix += SamplePrefix
	}
	return root
}

// SampleVideoPath 校验发布清单中的固定指纹、大小和文件名，返回相对于样例根的路径。
func SampleVideoPath(object Object) (string, bool) {
	// 指纹来自 test-data-v1 的已校验 manifest，完整录制和多个 Episode 共用的文件不在其中。
	for _, clip := range []struct {
		dir  string
		hash string
		size int64
	}{
		{"so101-d1v2-cube-pick-place-clip", "FsV2CJLD-VYPl85Gv5LLI7ddZX2_", 1696393},
		{"so101-d2v1-case-open-clip", "FlhMB9Ekc0AS4wTWVmC7pGcjQ_vd", 1786942},
		{"so101-d3v1-pen-cup-clip", "FpflIlOO3Ps2QR-q9VKdeA-yxVO2", 1859474},
		{"so101-d4v1-push-box-clip", "FiAkf8HqX5yNt05SGjh0Qk3EpVrG", 1797989},
	} {
		path := "clips/" + clip.dir + "/videos/" + SampleFrontCamera + "/chunk-000/file-000.mp4"
		if object.Hash == clip.hash && object.Size == clip.size && strings.HasSuffix("/"+object.Key, "/"+SamplePrefix+path) {
			return path, true
		}
	}
	return "", false
}
