// 本文件定义公开样例和在线测试的录制空间子目录及单次文件流。
package storage

import "io"

// SamplePrefix 将公开测试集与临时算子素材、用户原始录制分开。
const SamplePrefix = "test_data/"

// TestMediaPrefix 隔离临时测试素材，不作为 LeRobot 录制列举。
const TestMediaPrefix = "_operator-tests/"

// TestMedia 携带经过格式校验的内容，不能由客户端指定对象名或目录。
type TestMedia struct {
	Format string
	Size   int64
	Body   io.Reader
}
