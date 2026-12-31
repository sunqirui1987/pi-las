// Package formats 根据授权目录的对象和文件内容识别原始录制，禁止混合目录被静默归类。
package formats

import (
	"context"
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/rosbag2"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Reader 按固定对象修订读取索引和容器签名。
type Reader interface {
	// ObjectReader 有界读取元数据。
	lerobot.ObjectReader
	// ReadRange 读取固定修订的有限字节区间，参数为偏移和长度。
	ReadRange(context.Context, string, storage.Location, storage.Object, int64, int64) ([]byte, error)
}

// ContainerFile 只公开登记目录内的相对路径及经解析的摘要。
type ContainerFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Detail string `json:"detail"`
}

// Report 区分有语义索引的 Episode 和仅核对过容器的文件。
type Report struct {
	Bytes      int64           `json:"bytes"`
	Messages   *int64          `json:"-"`
	Containers []ContainerFile `json:"-"`
	Topics     []rosbag2.Topic `json:"-"`
	Detail     string          `json:"detail,omitempty"`
	RecordedAt *time.Time      `json:"recorded_at,omitempty"`
	Format     string          `json:"format"`
	Files      int             `json:"files,omitempty"`
	Episodes   int             `json:"episodes"`
	Cameras    int             `json:"cameras"`
	Revision   string          `json:"input_revision"`
	Device     string          `json:"device,omitempty"`
	DurationNS *int64          `json:"duration_ns,omitempty"`
}

// Inspect 拒绝混合录制根，独立分片只累计文件数，不推断 Episode。
func Inspect(ctx context.Context, reader Reader, workspace string, root storage.Location, objects []storage.Object) (Report, error) {
	var report Report
	var budget containerBudget
	var metadata storage.Object
	files := make(map[string]bool)
	for _, object := range objects {
		if object.Size < 0 || object.Size > math.MaxInt64-report.Bytes {
			return Report{}, domain.Problem("DATASET_LIMIT", "location", "对象长度无效")
		}
		report.Bytes += object.Size
		if object.Key == root.Prefix+"metadata.yaml" {
			metadata = object
			continue
		}
		var format string
		switch strings.ToLower(path.Ext(object.Key)) {
		case ".h5", ".hdf5":
			format = "HDF5"
		case ".mcap":
			format = "MCAP"
		case ".db3":
			format = "SQLITE3"
		case ".bag":
			format = "ROSBAG1"
		default:
			if object.Key != root.Prefix+"meta/info.json" {
				continue
			}
			format = "LEROBOT_V3"
		}
		if report.Format != "" && report.Format != format {
			return Report{}, domain.Problem("INVALID_INPUT", "location", "包含多种录制容器，请分别选择目录")
		}
		report.Format = format
		if format == "LEROBOT_V3" {
			continue
		}
		if err := budget.reserve(object.Size); err != nil {
			return Report{}, err
		}
		if format == "HDF5" && report.Files > 0 {
			return Report{}, invalidFormat("请为每条 HDF5 录制选择一个独立目录")
		}
		if err := inspectContainer(ctx, reader, workspace, root, object, &report); err != nil {
			return Report{}, err
		}
		files[strings.TrimPrefix(object.Key, root.Prefix)] = true
		report.Files++
	}
	if metadata.Key != "" && (report.Format == "MCAP" || report.Format == "SQLITE3") {
		body, err := reader.ReadSmall(ctx, workspace, root, metadata, 1<<20)
		if err != nil {
			return Report{}, err
		}
		bag, err := rosbag2.Parse(body, report.Format, files)
		if err != nil {
			return Report{}, err
		}
		report.Messages = bag.Messages
		report.Topics = bag.Topics
		report.RecordedAt = bag.RecordedAt
		report.DurationNS = bag.DurationNS
		if bag.Messages != nil {
			report.Detail = fmt.Sprintf("ROS 2 清单 · %d 条消息", *bag.Messages)
		}
	}
	switch report.Format {
	case "LEROBOT_V3":
		records, err := lerobot.Scan(ctx, reader, workspace, root, objects)
		if err != nil {
			return Report{}, err
		}
		if len(records) == 0 {
			return Report{}, domain.Problem("NO_READABLE_SAMPLE", "location", "目录中没有可用的 Episode")
		}
		if err := lerobot.ValidateFrames(ctx, reader, workspace, root, records); err != nil {
			return Report{}, err
		}
		report.Episodes = len(records)
		report.Cameras = len(records[0].Episode.Cameras)
		report.Device = records[0].Robot
		var nanos int64
		for _, record := range records {
			for _, camera := range record.Episode.Cameras {
				if camera.Object.Size > lerobot.MaxVideoBytes {
					return Report{}, domain.Problem("DATASET_LIMIT", "location", "单个视频分片超过 128 MiB，请按录制分片后登记")
				}
			}
			nanos += int64(float64(record.Episode.Length) * 1e9 / record.Episode.FPS)
		}
		report.DurationNS = &nanos
	case "":
		return Report{}, domain.Problem("INVALID_INPUT", "location", "请选择视频录制、ROS bag、MCAP、HDF5 或 SQLite3 (.db3) 目录")
	}
	return report, nil
}
