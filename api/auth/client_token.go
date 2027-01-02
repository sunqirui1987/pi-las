// 本文件验证客户 Bearer 凭证，按摘要重新查询可用身份。
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const clientKeyPrefix = "sk-pilas-"

// NewClientKey 生成 24 字节随机值，凭证本身不携带身份或权限。
func NewClientKey() string {
	var secret [24]byte
	rand.Read(secret[:])
	return clientKeyPrefix + base64.RawURLEncoding.EncodeToString(secret[:])
}

// IsClientKey 只检查短 Key 格式，身份与有效期由仓储核验。
func IsClientKey(raw string) bool {
	value, ok := strings.CutPrefix(raw, clientKeyPrefix)
	if !ok || len(value) != 32 {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(decoded) == 24
}

// ClientTokenLookup 按摘要读取当前可用的客户授权。
type ClientTokenLookup interface {
	// ClientIdentity 按摘要解析当前有效的共享工作台客户身份。
	ClientIdentity(context.Context, string) (Identity, error)
}

// ClientAuthenticator 在每次客户请求时重新读取授权，撤销无需重启。
type ClientAuthenticator struct {
	lookup ClientTokenLookup
	signer *JWT
}

// NewClientAuthenticator 注入客户令牌查询。
func NewClientAuthenticator(lookup ClientTokenLookup, root [32]byte) *ClientAuthenticator {
	return &ClientAuthenticator{lookup: lookup, signer: NewJWT(root, ClientAudience)}
}

// Authenticate 只从客户令牌解析工作台身份，不从请求读取角色或范围。
func (a *ClientAuthenticator) Authenticate(ctx context.Context, token string) (Identity, error) {
	if IsClientKey(token) {
		return a.lookup.ClientIdentity(ctx, TokenDigest(token))
	}
	// 已发放的客户 JWT 在原有效期内仍需同时通过签名与数据库校验。
	subject := a.signer.Subject(token)
	if subject == "" {
		return Identity{}, InvalidClientToken()
	}
	actor, err := a.lookup.ClientIdentity(ctx, TokenDigest(token))
	if err != nil {
		return Identity{}, err
	}
	if actor.Subject != subject {
		return Identity{}, InvalidClientToken()
	}
	return actor, nil
}

// InvalidClientToken 返回统一的无效凭证响应。
func InvalidClientToken() error {
	return domain.Problem("UNAUTHENTICATED", "", "请提供有效的访问凭证")
}

// KeyResolver 在排队或提交后续操作前复核调用方凭证。
type KeyResolver interface {
	// ResolveToken 只按工作台和公开编号查询，写事务内与撤销互斥。
	ResolveToken(context.Context, string, string) (Identity, error)
}
