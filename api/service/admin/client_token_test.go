// 本文件验证客户令牌的签发范围、格式与摘要存储。
package admin

import (
	"context"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// tokenRepository 捕获签发行，其他方法不参与本测试。
type tokenRepository struct {
	inserted *entity.ClientToken
}

// Insert 保存签发行副本供断言。
func (r *tokenRepository) Insert(_ context.Context, token *entity.ClientToken) error {
	copy := *token
	r.inserted = &copy
	return nil
}

// List 返回空列表。
func (r *tokenRepository) List(context.Context, string) ([]entity.ClientToken, error) {
	return nil, nil
}

// Revoke 在签发测试中不会调用。
func (r *tokenRepository) Revoke(context.Context, string, string) error {
	return nil
}

// TestIssueCreatesUnifiedClientKey 验证签发接口按工作台保存摘要且使用统一客户格式。
func TestIssueCreatesUnifiedClientKey(t *testing.T) {
	repository := &tokenRepository{}
	service := NewClientTokenService(repository)
	ctx := auth.WithIdentity(t.Context(), auth.Identity{
		Subject:     "admin",
		WorkspaceID: domain.WorkspaceID,
		Admin:       true,
		Kind:        auth.ConsoleSession,
	})
	issued, err := service.Issue(ctx, "自动运行")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(issued.Secret, auth.ClientTokenPrefix) {
		t.Fatal("新 Key 未使用统一客户格式")
	}
	if repository.inserted == nil || repository.inserted.WorkspaceID != domain.WorkspaceID {
		t.Fatal("签发行未保存工作台范围")
	}
	if repository.inserted.Digest != auth.TokenDigest(issued.Secret) {
		t.Fatal("签发行必须保存凭证摘要")
	}
}
