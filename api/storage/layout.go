// 本文件集中定义七牛托管根内的物理对象路径。LeRobot 的逻辑相对路径独立保留。
package storage

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

const (
	// RawPrefix 存放按内容复用的原始视频，包含 RGB 和深度视频。
	RawPrefix = "input/raw/"
	// RecordPrefix 存放设备分片、录制索引和标准化轨迹。
	RecordPrefix = "input/record/"
	// WorkflowPrefix 存放工作流和人工校对的不可变版本。
	WorkflowPrefix = "output/workflow/"
	// TrainPrefix 存放训练发布选择和修订清单。
	TrainPrefix = "output/train/"
	// ExportPrefix 只用于用户明确要求的独立交付。
	ExportPrefix = WorkflowPrefix + "exports/"
)

// VideoKey 在同一授权根和工作台内跨录制复用完全相同的 MP4，机位与帧范围由各自索引决定。
func VideoKey(workspace string, body []byte) string {
	return fmt.Sprintf("%s%x/%x.mp4", RawPrefix, sha256.Sum256([]byte(workspace)), sha256.Sum256(body))
}

// RecordingKey 将标准目录中的逻辑文件映射到物理键，只有视频进入共享区。
func RecordingKey(workspace, prefix, path string, body []byte) string {
	if strings.HasPrefix(path, "videos/") && strings.HasSuffix(path, ".mp4") {
		return VideoKey(workspace, body)
	}
	return prefix + path
}
