// 本文件定义在线测试专用的录制空间子目录和单次文件流。
package storage

import "io"

// TestMediaPrefix 隔离临时测试素材，不作为 LeRobot 录制列举。
const TestMediaPrefix = "_operator-tests/"

// TestMedia 携带经过格式校验的内容，不能由客户端指定对象名或目录。
type TestMedia struct {
	Format string
	Size   int64
	Body   io.Reader
}
