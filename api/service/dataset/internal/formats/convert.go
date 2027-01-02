// 本文件把已核验的容器读成一条有明确时钟的录制，格式解析只接触本次授权的字节。
package formats

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/internal/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// MaxInputBytes 限制一个录制根参与转换的原始分片总字节数。
const MaxInputBytes = 128 << 20

// containerBudget 仅累计待解码的原始容器，目录辅助文件不占转换预算。
type containerBudget int64

// reserve 在读取分片前检查剩余额度，预检与实际转换使用同一边界。
func (used *containerBudget) reserve(size int64) error {
	if size <= 0 || size > MaxInputBytes-int64(*used) {
		return domain.Problem("DATASET_LIMIT", "format", "单次转换的原始录制不能超过 128 MiB")
	}
	*used += containerBudget(size)
	return nil
}

// metadata 允许原件显式声明任务、设备以及 HDF5 缺少的帧率。
type metadata struct {
	ActionTopics []string `json:"action_topics,omitempty"`
	FPS          int      `json:"fps"`
	Task         string   `json:"task"`
	Robot        string   `json:"robot_type"`
}

// invalidFormat 只向成员展示固定诊断，不回显上游路径和反序列化错误。
func invalidFormat(message string) error {
	return domain.Problem("INVALID_INPUT", "format", message)
}

// ConversionReader 将下载流限制在已固定修订的原件内。
type ConversionReader interface {
	// Reader 校验元数据和格式。
	Reader
	// ReadStream 依次读取原始字节，返回前完成长度、摘要和修订校验。
	ReadStream(context.Context, string, storage.Location, storage.Object, int64, func(io.Reader) error) error
}

// Convert 在后台任务中组装完整的 LeRobot 文件，任何通道失败都不返回半成品。
func Convert(ctx context.Context, reader ConversionReader, workspace string, root storage.Location, report Report, objects []storage.Object) (map[string][]byte, error) {
	var meta metadata
	files := make(map[string]storage.Object, len(objects))
	for _, object := range objects {
		name := strings.TrimPrefix(object.Key, root.Prefix)
		files[name] = object
		if name != "pi_las.json" {
			continue
		}
		body, err := reader.ReadSmall(ctx, workspace, root, object, 16<<10)
		if err != nil {
			return nil, err
		}
		if json.Unmarshal(body, &meta) != nil || meta.FPS < 0 || meta.FPS > 1000 || len(meta.Task) > 1024 || len(meta.Robot) > 120 {
			return nil, invalidFormat("请核对 pi_las.json 的 fps、task 和 robot_type")
		}
	}
	if strings.TrimSpace(meta.Task) == "" {
		meta.Task = "未提供任务"
	}
	var streams recording
	if len(meta.ActionTopics) > 0 {
		if report.Format == "HDF5" || len(meta.ActionTopics) > 32 {
			return nil, invalidFormat("仅允许为 ROS 容器指定控制话题")
		}
		streams.actions = make(map[string]bool)
		for _, topic := range meta.ActionTopics {
			if !topicName.MatchString(topic) || streams.actions[topic] {
				return nil, invalidFormat("控制话题名称重复或无效")
			}
			streams.actions[topic] = true
		}
	}
	var channels []*lerobot.Channel
	var budget containerBudget
	for _, part := range report.Containers {
		object := files[part.Name]
		if err := budget.reserve(object.Size); err != nil {
			return nil, err
		}
		// ROS 1 需要从尾部连接索引跳回数据块，仍在单份录制预算内随机访问。
		if report.Format == "ROSBAG1" {
			body, err := reader.ReadSmall(ctx, workspace, root, object, object.Size)
			if err != nil {
				return nil, err
			}
			if err := streams.bag(ctx, body); err != nil {
				return nil, err
			}
			continue
		}
		err := reader.ReadStream(ctx, workspace, root, object, object.Size, func(input io.Reader) error {
			switch report.Format {
			case "MCAP":
				return streams.mcap(ctx, input)
			case "SQLITE3":
				return withFile(input, object.Size, func(path string) error {
					return streams.db3(ctx, path)
				})
			case "HDF5":
				if len(report.Containers) != 1 {
					return invalidFormat("请为每条 HDF5 录制选择一个独立目录")
				}
				return withFile(input, object.Size, func(path string) error {
					var readErr error
					channels, readErr = readHDF5(ctx, path, meta.FPS)
					return readErr
				})
			default:
				return invalidFormat("该录制格式无法转换为 LeRobot")
			}
		})
		if err != nil {
			return nil, err
		}
	}
	if report.Format != "HDF5" {
		var err error
		channels, err = streams.channels(ctx, report)
		if err != nil {
			return nil, err
		}
	}
	if len(channels) == 0 {
		return nil, invalidFormat("没有可读取的录制通道")
	}
	return lerobot.Build(ctx, meta.Robot, meta.Task, channels)
}

// withFile 仅为需要文件句柄的只读解码器创建私有临时文件，不使用外部文件名。
func withFile(body io.Reader, size int64, read func(string) error) (err error) {
	file, err := os.CreateTemp("", "pilas-input-*")
	if err != nil {
		return temporaryFailure()
	}
	defer func() {
		if removeErr := os.Remove(file.Name()); removeErr != nil {
			err = errors.Join(err, temporaryFailure())
		}
	}()
	n, writeErr := io.Copy(file, body)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil || n != size {
		return temporaryFailure()
	}
	return read(file.Name())
}

// temporaryFailure 标注临时文件读写阶段，避免将系统路径带入日志。
func temporaryFailure() error {
	return logging.Diagnose(errors.New("录制转换临时文件操作失败"), logging.Failure{
		Component: "dataset",
		Operation: "convert_recording",
		Reason:    "temporary_file",
	})
}
