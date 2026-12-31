// 本文件把已核验的容器读成一条有明确时钟的录制，格式解析只接触本次授权的字节。
package formats

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/internal/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// MaxInputBytes 限制一个录制根参与转换的原始分片总字节数。
const MaxInputBytes = 128 << 20

// metadata 允许原件显式声明任务、设备以及 HDF5 缺少的帧率。
type metadata struct {
	FPS   int    `json:"fps"`
	Task  string `json:"task"`
	Robot string `json:"robot_type"`
}

// invalidFormat 只向成员展示固定诊断，不回显上游路径和反序列化错误。
func invalidFormat(message string) error {
	return domain.Problem("INVALID_INPUT", "format", message)
}

// Convert 在后台任务中组装完整的 LeRobot 文件，任何通道失败都不返回半成品。
func Convert(ctx context.Context, reader Reader, workspace string, root storage.Location, report Report, objects []storage.Object) (map[string][]byte, error) {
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
	var channels []*lerobot.Channel
	remaining := int64(MaxInputBytes)
	for _, part := range report.Containers {
		object := files[part.Name]
		if object.Size <= 0 || object.Size > remaining {
			return nil, domain.Problem("DATASET_LIMIT", "format", "单次转换的原始录制不能超过 128 MiB")
		}
		remaining -= object.Size
		body, err := reader.ReadSmall(ctx, workspace, root, object, object.Size)
		if err != nil {
			return nil, err
		}
		if int64(len(body)) != object.Size {
			return nil, invalidFormat("录制文件长度与目录不一致")
		}
		switch report.Format {
		case "MCAP":
			err = streams.mcap(ctx, body)
		case "ROSBAG1":
			err = streams.bag(ctx, body)
		case "SQLITE3":
			err = withFile(body, func(path string) error {
				return streams.db3(ctx, path)
			})
		case "HDF5":
			if len(report.Containers) != 1 {
				return nil, invalidFormat("请为每条 HDF5 录制选择一个独立目录")
			}
			err = withFile(body, func(path string) error {
				var readErr error
				channels, readErr = readHDF5(ctx, path, meta.FPS)
				return readErr
			})
		default:
			return nil, invalidFormat("该录制格式无法转换为 LeRobot")
		}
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
func withFile(body []byte, read func(string) error) (err error) {
	file, err := os.CreateTemp("", "pilas-input-*")
	if err != nil {
		return temporaryFailure()
	}
	defer func() {
		if removeErr := os.Remove(file.Name()); removeErr != nil {
			err = errors.Join(err, temporaryFailure())
		}
	}()
	n, writeErr := file.Write(body)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil || n != len(body) {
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
