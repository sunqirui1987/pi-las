// Package projecttoken 管理属于项目的客户令牌，不使用浏览器会话凭证调用客户接口。
package projecttoken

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

// Token 是项目管理员可列出的令牌元数据。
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
func tokenView(row entity.ProjectToken) Token {
	return Token{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt}
}

// List 读取指定项目的令牌列表。
func (s *Service) List(ctx context.Context, project string) ([]Token, error) {
	rows, err := s.tokens.List(ctx, project)
	if err != nil {
		return nil, err
	}
	result := make([]Token, 0, len(rows))
	for _, row := range rows {
		result = append(result, tokenView(row))
	}
	return result, nil
}

// IssueClient 签发统一客户 API Key，不接收或保存 scopes。
func (s *Service) IssueClient(ctx context.Context, project, name string) (IssuedToken, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return IssuedToken{}, domain.Problem("INVALID_INPUT", "name", "名称须为 1 至 80 个字符且不能包含控制字符")
	}
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return IssuedToken{}, err
	}
	secret := "pi_client_" + base64.RawURLEncoding.EncodeToString(entropy[:])
	row := entity.ProjectToken{
		ID: domain.ID("tok_"), ProjectID: project, Name: name,
		Digest: auth.TokenDigest(secret), ClientType: auth.ProjectTokenClientType, Actions: []string{},
	}
	if err := s.tokens.Insert(ctx, &row); err != nil {
		return IssuedToken{}, err
	}
	return IssuedToken{Token: tokenView(row), Secret: secret}, nil
}

// Issue 保留协调期间的旧调用签名；actions 不参与授权或保存，新代码应调用 IssueClient。
func (s *Service) Issue(ctx context.Context, project, name string, _ []string) (IssuedToken, error) {
	return s.IssueClient(ctx, project, name)
}

// Revoke 按项目撤销令牌，后续客户请求无法通过认证。
func (s *Service) Revoke(ctx context.Context, projectID, id string) error {
	return s.tokens.Revoke(ctx, projectID, id)
}
