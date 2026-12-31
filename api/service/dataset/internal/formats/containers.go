// 本文件为独立解析器提供授权字节窗口，首文件摘要仅供预检展示。
package formats

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/hdf5"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/mcap"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/rosbag1"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/sqlite3"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// inspectContainer 限制每个文件至多读取两个窗口，大文件不下载正文。
func inspectContainer(ctx context.Context, reader Reader, workspace string, root storage.Location, object storage.Object, report *Report) error {
	if object.Size < 16 {
		return domain.Problem("INVALID_INPUT", "location", "录制文件不完整")
	}
	length := min(object.Size, 64<<10)
	head, err := reader.ReadRange(ctx, workspace, root, object, 0, length)
	if err != nil {
		return err
	}
	var detail string
	switch report.Format {
	case "MCAP":
		tail := head
		if object.Size > length {
			tail, err = reader.ReadRange(ctx, workspace, root, object, object.Size-length, length)
			if err != nil {
				return err
			}
		}
		info, err := mcap.Parse(head, tail, object.Size)
		if err != nil {
			return err
		}
		detail = "已核验文件头和尾部索引"
		if info.Messages > 0 {
			detail = fmt.Sprintf("%d 个通道 · %d 条消息", info.Channels, info.Messages)
			if info.StartNS > 0 && info.EndNS <= math.MaxInt64 {
				start := time.Unix(0, int64(info.StartNS)).UTC()
				if !start.After(time.Now().Add(5 * time.Minute)) {
					report.RecordedAt = &start
				}
				if info.EndNS > info.StartNS {
					duration := int64(info.EndNS - info.StartNS)
					report.DurationNS = &duration
				}
			}
		}
	case "ROSBAG1":
		info, err := rosbag1.Parse(head, object.Size)
		if err != nil {
			return err
		}
		detail = fmt.Sprintf("%d 个连接 · %d 个数据块", info.Connections, info.Chunks)
	case "HDF5":
		info, err := hdf5.Parse(head, object.Size)
		if err != nil {
			return err
		}
		detail = fmt.Sprintf("超级块 v%d · %d 位地址", info.Version, 8*info.OffsetSize)
	case "SQLITE3":
		info, err := sqlite3.Parse(head, object.Size)
		if err != nil {
			return err
		}
		detail = fmt.Sprintf("%d 页 · 每页 %d 字节", info.Pages, info.PageSize)
	default:
		return domain.Problem("INVALID_INPUT", "location", "未找到对应的格式读取器")
	}
	report.Containers = append(report.Containers, ContainerFile{
		Name:   strings.TrimPrefix(object.Key, root.Prefix),
		Size:   object.Size,
		Detail: detail,
	})
	if report.Files == 0 {
		report.Detail = detail
	} else {
		// 多文件的整段时间必须由录制清单明确给出，不取任一分片时间。
		report.RecordedAt = nil
		report.DurationNS = nil
	}
	return nil
}
