// Package auth 统一管理工作台身份、凭证认证与平台设置权限，不依赖 HTTP 或具体业务服务。
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

// SessionCookie 是控制台会话的唯一 Cookie 名称。
const SessionCookie = "pilas_session"

// Kind 区分客户令牌与控制台会话，防止一种凭证被另一组路由接受。
type Kind string

const (
	// APIKey 只用于客户 Bearer 认证，不代表任何控制台账号。
	APIKey Kind = "client_token"
	// ConsoleSession 只用于控制台会话 Cookie。
	ConsoleSession Kind = "console_session"
)

// Identity 记录服务端解析的调用方和工作台，只有登录会话可以管理平台。
type Identity struct {
	Subject     string
	WorkspaceID string
	Kind        Kind
	Admin       bool
	// DeviceKeyID 仅在外部上传限定到录制后保留原调用方，用于提交前复核换绑。
	DeviceKeyID string
}

// identityKey 隔离认证上下文键。
type identityKey struct{}

// WithIdentity 供认证中间件绑定服务端解析的身份。
func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, identity)
}

// fromContext 读取认证中间件绑定的身份。
func fromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityKey{}).(Identity)
	return identity, ok
}

// TokenDigest 计算凭证摘要，不持久化明文。
func TokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
