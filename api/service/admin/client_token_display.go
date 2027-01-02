// 本文件隔离工作台密钥展示与认证，同源调用按编号读取单条凭证。
package admin

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// DisplayToken 只在同源控制台返回完整值，无法解密的记录仅返回元数据和状态。
type DisplayToken struct {
	Token
	Secret string `json:"secret,omitempty"`
	State  string `json:"state"`
}

// keyContext 把密文与本工作台、本条记录和创建者绑定，禁止跨行替换。
func keyContext(row entity.ClientToken) []byte {
	return []byte(strings.Join([]string{"pi-las/client-token/v1", row.WorkspaceID, row.ID, row.Owner, row.Digest}, "\x00"))
}

// Display 为当前工作台成员解密有效 Key，空编号用于管理页列表。单条损坏不影响其他凭证的管理与撤销。
func (s *ClientTokenService) Display(ctx context.Context, id string) ([]DisplayToken, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.tokens.Display(ctx, actor.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	result := make([]DisplayToken, len(rows))
	for i, row := range rows {
		item := DisplayToken{Token: tokenView(row), State: "unavailable"}
		if row.SecretCipher != nil {
			body, err := s.cipher.Open(nil, nil, row.SecretCipher, keyContext(row))
			secret := string(body)
			if err == nil && auth.TokenDigest(secret) == row.Digest && (auth.IsClientKey(secret) || s.legacy.Subject(secret) == row.ID) {
				item.State = "visible"
				item.Secret = secret
			}
		}
		result[i] = item
	}
	return result, nil
}
