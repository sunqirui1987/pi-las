// Package clienttoken 管理共享工作台的客户令牌，不使用浏览器会话凭证调用客户接口。
package clienttoken

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// Token 是平台管理员可列出的令牌元数据。
type Token struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// IssuedToken 只在创建成功时返回一次明文。
type IssuedToken struct {
	Token
	Secret string `json:"secret"`
}

// tokenView 投影不含摘要或明文的字段。
func tokenView(row entity.ClientToken) Token {
	return Token{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt}
}

// List 读取指定工作台的令牌列表。
func (s *Service) List(ctx context.Context, workspaceID string) ([]Token, error) {
	rows, err := s.tokens.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	result := make([]Token, 0, len(rows))
	for _, row := range rows {
		result = append(result, tokenView(row))
	}
	return result, nil
}

// Issue 签发统一客户 API Key，不接收或保存 scopes。
func (s *Service) Issue(ctx context.Context, workspaceID, name string) (IssuedToken, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return IssuedToken{}, domain.Problem("INVALID_INPUT", "name", "名称须为 1 至 80 个字符且不能包含控制字符")
	}
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return IssuedToken{}, err
	}
	secret := auth.ClientTokenPrefix + base64.RawURLEncoding.EncodeToString(entropy[:])
	row := entity.ClientToken{
		ID:          domain.ID("tok_"),
		WorkspaceID: workspaceID,
		Name:        name,
		Digest:      auth.TokenDigest(secret),
	}
	if err := s.tokens.Insert(ctx, &row); err != nil {
		return IssuedToken{}, err
	}
	return IssuedToken{Token: tokenView(row), Secret: secret}, nil
}

// Revoke 按工作台撤销令牌，后续客户请求无法通过认证。
func (s *Service) Revoke(ctx context.Context, workspaceID, id string) error {
	return s.tokens.Revoke(ctx, workspaceID, id)
}
