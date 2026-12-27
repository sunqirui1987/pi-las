// Package auth 将客户凭证或控制台会话解析为同一份工作台身份，不授予额外权限。
package auth

import "context"

// SessionCookie 是控制台会话的唯一 Cookie 名称。
const SessionCookie = "pilas_session"

// Kind 区分客户令牌与控制台会话，防止一种凭证被另一组路由接受。
type Kind string

const (
	// ClientToken 只用于客户 Bearer 认证。
	ClientToken Kind = "client_token"
	// ConsoleSession 只用于控制台会话 Cookie。
	ConsoleSession Kind = "console_session"
)

// Identity 保存服务端授权配置中的调用方、工作台和动作，不包含原始凭证。
type Identity struct {
	Subject     string
	WorkspaceID string
	Actions     []string
	Kind        Kind
	Role        string
}

// identityKey 隔离认证上下文键。
type identityKey struct{}

// WithIdentity 供认证中间件绑定服务端解析的身份。
func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, identity)
}

// FromContext 读取认证中间件绑定的身份。
func FromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityKey{}).(Identity)
	return identity, ok
}
