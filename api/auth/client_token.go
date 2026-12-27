package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// ClientTokenPrefix 是签发和认证共同采用的客户令牌前缀。
const ClientTokenPrefix = "pi_client_"

// ClientTokenLookup 按摘要读取当前可用的客户授权。
type ClientTokenLookup interface {
	// ClientIdentity 按摘要解析当前有效的共享工作台客户身份。
	ClientIdentity(context.Context, string) (Identity, error)
}

// ClientAuthenticator 在每次客户请求时重新读取授权，撤销无需重启。
type ClientAuthenticator struct {
	lookup ClientTokenLookup
}

// NewClientAuthenticator 注入客户令牌查询。
func NewClientAuthenticator(lookup ClientTokenLookup) *ClientAuthenticator {
	return &ClientAuthenticator{lookup: lookup}
}

// TokenDigest 计算凭证摘要，不持久化明文。
func TokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

// Authenticate 只从客户令牌解析工作台身份，不从请求读取角色或范围。
func (a *ClientAuthenticator) Authenticate(ctx context.Context, token string) (Identity, error) {
	const minBytes, maxBytes = 32, 1024
	if len(token) < minBytes || len(token) > maxBytes || !strings.HasPrefix(token, ClientTokenPrefix) {
		return Identity{}, InvalidClientToken()
	}
	return a.lookup.ClientIdentity(ctx, TokenDigest(token))
}

// InvalidClientToken 返回统一的无效凭证响应。
func InvalidClientToken() error {
	return domain.Problem("UNAUTHENTICATED", "", "请提供有效的访问凭证")
}
