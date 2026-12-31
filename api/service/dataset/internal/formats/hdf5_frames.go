// 本文件只把已知的 HDF5 状态与动作矩阵映射为轨迹，绝不按文件名推断时钟。
package formats

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/scigolib/hdf5"
	"github.com/sunqirui1987/pi-las/api/service/internal/lerobot"
)

// readHDF5 读取单条录制的一维或二维数值列，不开放 HDF5 外部文件引用。
func readHDF5(ctx context.Context, path string, fps int) (channels []*lerobot.Channel, err error) {
	invalid := invalidFormat("HDF5 需要等长的 action 或 observations/qpos 数值轨迹")
	file, err := hdf5.Open(path)
	if err != nil {
		return nil, invalid
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, temporaryFailure())
		}
	}()
	file.SetReadLimit(64 << 20)
	attrs, err := file.Root().Attributes()
	if err != nil {
		return nil, invalid
	}
	for _, attr := range attrs {
		if attr.Name != "fps" {
			continue
		}
		value, err := attr.ReadValue()
		if err != nil {
			return nil, invalid
		}
		var rate float64
		switch n := value.(type) {
		case int64:
			rate = float64(n)
		case int32:
			rate = float64(n)
		case float64:
			rate = n
		case float32:
			rate = float64(n)
		default:
			return nil, invalidFormat("HDF5 的 fps 必须为数值")
		}
		if rate < 1 || rate > 1000 || math.Trunc(rate) != rate || fps != 0 && float64(fps) != rate {
			return nil, invalidFormat("HDF5 的 fps 无效或与 pi_las.json 不一致")
		}
		fps = int(rate)
	}
	if fps == 0 {
		return nil, invalidFormat("HDF5 需要根属性 fps 或同目录 pi_las.json 中的整数 fps（1–1000）")
	}
	columns := map[string]*hdf5.Dataset{}
	var hasImages bool
	file.Walk(func(name string, item hdf5.Object) {
		if column, ok := item.(*hdf5.Dataset); ok {
			if strings.HasPrefix(name, "/observations/images/") {
				hasImages = true
			}
			columns[name] = column
		}
	})
	if hasImages {
		return nil, invalidFormat("当前 HDF5 仅支持数值轨迹，带图像的录制请先转换为 LeRobot")
	}
	rows := 0
	for _, name := range []string{"/observations/qpos", "/observation.state", "/action"} {
		column := columns[name]
		if column == nil {
			continue
		}
		dims, err := column.Shape()
		if err != nil || len(dims) < 1 || len(dims) > 2 || dims[0] == 0 || dims[0] > 100000 || rows != 0 && rows != int(dims[0]) {
			return nil, invalid
		}
		rows = int(dims[0])
		width := 1
		if len(dims) == 2 {
			if dims[1] < 1 || dims[1] > 4096 {
				return nil, invalid
			}
			width = int(dims[1])
		}
		if rows*width > 8000000 {
			return nil, invalid
		}
		values, err := column.Read()
		if err != nil || len(values) != rows*width {
			return nil, invalid
		}
		axes := make([]string, width)
		for i := range axes {
			axes[i] = strconv.Itoa(i)
		}
		c := &lerobot.Channel{Key: strings.TrimPrefix(name, "/"), Action: name == "/action", Hz: float64(fps)}
		for i := range rows {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			sample := lerobot.Sample{Names: axes, Values: values[i*width : (i+1)*width]}
			if err := c.Add(int64(i)*1e9/int64(fps), sample); err != nil {
				return nil, invalid
			}
		}
		channels = append(channels, c)
	}
	if len(channels) == 0 {
		return nil, invalid
	}
	return channels, nil
}
