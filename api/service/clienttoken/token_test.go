package clienttoken

import (
	"context"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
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
	service := NewService(repository)
	issued, err := service.Issue(t.Context(), "workspace", "自动运行")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(issued.Secret, auth.ClientTokenPrefix) {
		t.Fatal("新 Key 未使用统一客户格式")
	}
	if repository.inserted == nil || repository.inserted.WorkspaceID != "workspace" {
		t.Fatal("签发行未保存工作台范围")
	}
	if repository.inserted.Digest != auth.TokenDigest(issued.Secret) {
		t.Fatal("签发行必须保存凭证摘要")
	}
}
