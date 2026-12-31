// 本文件隔离现场上传凭证，客户令牌与控制台会话都不能代替设备。
package auth

import (
	"context"
	"regexp"
)

// Device 表示只允许上报一次录制的设备身份。
const Device Kind = "device"

var deviceToken = regexp.MustCompile("^pi_capture_[a-f0-9]{64}$")

// DeviceLookup 按凭证摘要复核录制有效期与发起人状态。
type DeviceLookup interface {
	// DeviceIdentity 只返回服务端录制编号和工作台范围。
	DeviceIdentity(context.Context, string) (Identity, error)
}

// DeviceDigest 只接受设备专用格式，数据库和回执中不保存明文。
func DeviceDigest(token string) (string, error) {
	if !deviceToken.MatchString(token) {
		return "", InvalidClientToken()
	}
	return TokenDigest(token), nil
}

// AuthenticateDevice 在读取分片前查验当前授权。
func AuthenticateDevice(ctx context.Context, lookup DeviceLookup, token string) (Identity, error) {
	digest, err := DeviceDigest(token)
	if err != nil {
		return Identity{}, err
	}
	return lookup.DeviceIdentity(ctx, digest)
}

// RequireDevice 禁止用其他凭证访问录制通道。
func RequireDevice(ctx context.Context) (Identity, error) {
	return requireIdentity(ctx, Device)
}
