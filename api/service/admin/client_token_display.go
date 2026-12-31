// 本文件隔离工作台密钥展示与认证，同源调用示例按编号读取单条凭证。
package admin

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// DisplayToken 只在同源控制台按调用者身份投影完整值。缺失、无权访问与解密失败分别处理。
type DisplayToken struct {
	Token
	Secret string `json:"secret,omitempty"`
	State  string `json:"state"`
}

// keyContext 把密文与本工作台、本条记录和创建者绑定，禁止跨行替换。
func keyContext(row entity.ClientToken) []byte {
	return []byte(strings.Join([]string{"pi-las/client-token/v1", row.WorkspaceID, row.ID, row.Owner, row.Digest}, "\x00"))
}

// Display 仅为本人和管理员解密，空编号用于管理页列表。单条损坏不影响其他凭证的管理与撤销。
func (s *ClientTokenService) Display(ctx context.Context, id string) ([]DisplayToken, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.tokens.Display(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	result := make([]DisplayToken, len(rows))
	for i, row := range rows {
		item := DisplayToken{Token: tokenView(row), State: "private"}
		if actor.Admin || row.Owner == actor.Subject {
			item.State = "missing"
			if row.SecretCipher != nil {
				body, err := s.cipher.Open(nil, nil, row.SecretCipher, keyContext(row))
				if err != nil || auth.TokenDigest(string(body)) != row.Digest {
					item.State = "unavailable"
				} else {
					item.State = "visible"
					item.Secret = string(body)
				}
			}
		}
		result[i] = item
	}
	return result, nil
}

// Restore 只允许管理员用旧 Key 原值补存，不改变摘要、身份或任何调用权限。
func (s *ClientTokenService) Restore(ctx context.Context, id, secret string) error {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	if len(secret) < 32 || len(secret) > 1024 || !strings.HasPrefix(secret, auth.ClientTokenPrefix) || len(id) > 128 {
		return domain.Problem("INVALID_INPUT", "secret", "请提供这条记录对应的完整 API Key")
	}
	row := entity.ClientToken{ID: id, WorkspaceID: actor.WorkspaceID, Digest: auth.TokenDigest(secret)}
	encrypted := s.cipher.Seal(nil, nil, []byte(secret), keyContext(row))
	return s.tokens.Restore(ctx, actor.WorkspaceID, id, row.Digest, encrypted)
}
