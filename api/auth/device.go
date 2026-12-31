// 本文件定义采集服务校验录制关联后使用的内部身份。
package auth

import "context"

// Device 表示完成资源校验后的单条录制上下文，不是外部凭证。
const Device Kind = "device"

// RequireDevice 禁止用其他凭证访问录制通道。
func RequireDevice(ctx context.Context) (Identity, error) {
	return requireIdentity(ctx, Device)
}
