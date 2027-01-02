// 本文件允许工作台成员查看客户令牌，仅平台管理员可签发和撤销。
package admin

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// ClientTokens 持久化统一客户 API Key 的认证摘要和展示密文。
type ClientTokens interface {
	// Display 仅读取指定工作台的有效凭证及展示密文。
	Display(context.Context, string, string) ([]entity.ClientToken, error)
	// Insert 保存客户令牌摘要和密文。
	Insert(context.Context, *entity.ClientToken) error
	// List 查询当前范围的令牌元数据，不读取摘要。
	List(context.Context, string) ([]entity.ClientToken, error)
	// Revoke 删除指定范围内的令牌凭证，后续认证不再接受该令牌。
	Revoke(context.Context, string, string) error
}

// ClientTokenService 管理令牌的签发与撤销，不管理控制台会话。
type ClientTokenService struct {
	tokens ClientTokens
	cipher cipher.AEAD
	legacy *auth.JWT
}

// NewClientTokenService 复用 Bearer 认证查询使用的令牌仓储。
func NewClientTokenService(tokens ClientTokens, key []byte) (*ClientTokenService, error) {
	if len(key) != 32 {
		return nil, errors.New("工作台凭证加密需要 32 字节密钥")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &ClientTokenService{tokens: tokens, cipher: box, legacy: auth.NewJWT([32]byte(key), auth.ClientAudience)}, nil
}

// Token 是工作台成员可列出的令牌元数据。
type Token struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

// IssuedToken 只用于签发响应，不把凭证放入选择器。
type IssuedToken struct {
	Token
	Secret string `json:"secret"`
}

// tokenView 投影不含摘要或明文的字段。
func tokenView(row entity.ClientToken) Token {
	return Token{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt}
}

// List 按成员会话限定工作台，客户凭证不能读取令牌列表。
func (s *ClientTokenService) List(ctx context.Context) ([]Token, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.tokens.List(ctx, actor.WorkspaceID)
	if err != nil {
		return nil, err
	}
	result := make([]Token, 0, len(rows))
	for _, row := range rows {
		result = append(result, tokenView(row))
	}
	return result, nil
}

// Issue 按平台管理员会话签发工作台通用客户 API Key，不接受客户端指定权限。
func (s *ClientTokenService) Issue(ctx context.Context, name string, days int) (IssuedToken, error) {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return IssuedToken{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return IssuedToken{}, domain.Problem("INVALID_INPUT", "name", "名称须为 1 至 80 个字符且不能包含控制字符")
	}
	if days < 1 || days > 3650 {
		return IssuedToken{}, domain.Problem("INVALID_INPUT", "expires_in_days", "有效期须为 1 至 3650 天")
	}
	expires := time.Now().UTC().Truncate(time.Second).AddDate(0, 0, days)
	secret := auth.NewClientKey()
	row := entity.ClientToken{
		ID:          domain.ID("tok_"),
		ExpiresAt:   expires,
		Owner:       actor.Subject,
		WorkspaceID: actor.WorkspaceID,
		Name:        name,
		Digest:      auth.TokenDigest(secret),
	}
	row.SecretCipher = s.cipher.Seal(nil, nil, []byte(secret), keyContext(row))
	if err := s.tokens.Insert(ctx, &row); err != nil {
		return IssuedToken{}, err
	}
	return IssuedToken{Token: tokenView(row), Secret: secret}, nil
}

// Revoke 按工作台撤销令牌，后续客户请求无法通过认证。
func (s *ClientTokenService) Revoke(ctx context.Context, id string) error {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	return s.tokens.Revoke(ctx, actor.WorkspaceID, id)
}
