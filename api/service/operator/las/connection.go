// Package las 提供火山数据湖北京地域的异步算子，凭证仅在服务端装入外发请求。
package las

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// Credentials 包含 LAS 请求头密钥。
type Credentials struct {
	APIKey string
}

// Settings 仅用于平台管理员配置表单，未配置或解密失败时密钥为空。
type Settings struct {
	Configured bool
	APIKey     string
}

// Connections 在提交或续查时解析任务固定的工作台连接。
type Connections interface {
	// Connection 拒绝空修订、凭证损坏和轮换前的任务。
	Connection(context.Context, string, string) (Credentials, error)
}

// Changed 对外隐藏连接标识、凭证和解密细节。
func Changed() error {
	return domain.Problem("NO_ALLOWED_ROUTE", "las_connection", "火山数据湖连接未配置或已变化，请管理员核对密钥")
}
