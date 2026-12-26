package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const (
	// ProjectTokenClientType 标识统一客户执行能力，不表示控制台权限。
	ProjectTokenClientType = "client"
	projectTokenPrefix     = "pi_client_"
)

// ProjectTokenLookup 按摘要读取当前可用的项目授权。
type ProjectTokenLookup interface {
	// ProjectIdentity 按摘要解析当前有效的共享工作台客户身份；不接受旧个人令牌。
	ProjectIdentity(context.Context, string) (Identity, error)
}

// ProjectAuthenticator 在每次客户请求时重新读取授权，撤销无需重启。
type ProjectAuthenticator struct {
	lookup ProjectTokenLookup
}

// NewProjectAuthenticator 注入项目令牌查询。
func NewProjectAuthenticator(lookup ProjectTokenLookup) *ProjectAuthenticator {
	return &ProjectAuthenticator{lookup: lookup}
}

// TokenDigest 计算凭证摘要，不持久化明文。
func TokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

// Authenticate 只接受项目令牌，不使用请求提供的项目或角色。
func (a *ProjectAuthenticator) Authenticate(ctx context.Context, token string) (Identity, error) {
	const minBytes, maxBytes = 32, 1024
	if len(token) < minBytes || len(token) > maxBytes || !strings.HasPrefix(token, projectTokenPrefix) {
		return Identity{}, InvalidProjectToken()
	}
	return a.lookup.ProjectIdentity(ctx, TokenDigest(token))
}

// InvalidProjectToken 返回统一的无效凭证响应。
func InvalidProjectToken() error {
	return domain.Problem("UNAUTHENTICATED", "", "请提供有效的访问凭证")
}
