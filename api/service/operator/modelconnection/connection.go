// Package modelconnection 提供模型连接配置、凭证类型与受控 HTTPS 传输，不定义推理协议。
package modelconnection

import "github.com/sunqirui1987/pi-las/api/domain"

// Connection 只供网关调用模型接口，不通过目录或管理接口返回。
type Connection struct {
	BaseURL string
	APIKey  string
}

// Settings 是仅供管理员配置表单回填的连接资料。
type Settings struct {
	BaseURL      string
	APIKey       string
	Configured   bool
	DefaultModel string
}

// Update 是通过权限和格式校验的连接变更，同地址可留空保留密钥。
type Update struct {
	BaseURL      string
	APIKey       string
	DefaultModel string
}

// Changed 表示运行固定的模型连接已撤下或轮换。
func Changed() error {
	return domain.Problem("NO_ALLOWED_ROUTE", "model_connection", "模型连接未配置或已变更，请在管理后台核对配置")
}
