// 本文件使用官方格式写入库产生的合成录制验证元数据和损坏边界。
package formats_test

import (
	"os"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/hdf5"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/mcap"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/rosbag1"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/rosbag2"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/sqlite3"
)

// fixture 读取仅含两个合成数值的原始容器。
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestMCAP 验证分离的首尾窗口读取原始统计，越界定位记录不能降级为有效头部。
func TestMCAP(t *testing.T) {
	data := fixture(t, "one.mcap")
	size := int64(len(data))
	info, err := mcap.Parse(data[:128], data[128:], size)
	if err != nil || info.Messages != 2 || info.Profile != "ros2" || info.EndNS-info.StartNS != 4500000000 {
		t.Fatalf("MCAP 统计不符 %+v %v", info, err)
	}
	data[len(data)-21] = 255
	if _, err := mcap.Parse(data, data, size); err == nil {
		t.Fatal("不得接受越界摘要")
	}
}

// TestHDF5 核对新旧两种超级块和对象实际长度。
func TestHDF5(t *testing.T) {
	for name, version := range map[string]byte{"one.h5": 0, "latest.h5": 3} {
		data := fixture(t, name)
		info, err := hdf5.Parse(data, int64(len(data)))
		if err != nil || info.Version != version || info.Root == 0 {
			t.Fatal("HDF5 根对象地址无效")
		}
		if _, err := hdf5.Parse(data[:128], 128); err == nil {
			t.Fatal("不能登记截断的 HDF5 文件")
		}
	}
}

// TestBags 分别检查 ROS 1 索引与 ROS 2 清单，区分消息和数据库页数。
func TestBags(t *testing.T) {
	bag := fixture(t, "one.bag")
	info, err := rosbag1.Parse(bag, int64(len(bag)))
	if err != nil || info.Connections != 1 || info.Chunks != 1 {
		t.Fatal("ROS 1 连接数或数据块数不正确")
	}
	if _, err := rosbag1.Parse(bag[:128], 128); err == nil {
		t.Fatal("不能使用越界索引")
	}
	data := fixture(t, "sample/sample.db3")
	database, err := sqlite3.Parse(data, int64(len(data)))
	if err != nil || database.Pages != 8 || database.PageSize != 4096 {
		t.Fatal("SQLite3 未读取页结构")
	}
	data[16] = 0
	if _, err := sqlite3.Parse(data, int64(len(data))); err == nil {
		t.Fatal("零长度数据库页必须被拒绝")
	}
	manifest := fixture(t, "sample/metadata.yaml")
	meta, err := rosbag2.Parse(manifest, "SQLITE3", map[string]bool{"sample.db3": true})
	if err != nil || meta.Messages == nil || *meta.Messages != 2 || meta.RecordedAt == nil || meta.RecordedAt.Unix() != 1704067200 {
		t.Fatal("ROS 2 清单缺少录制时间或消息数")
	}
}
