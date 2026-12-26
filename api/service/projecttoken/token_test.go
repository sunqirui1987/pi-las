package projecttoken

import (
	"context"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// tokenRepository 捕获签发行，其他方法不参与本测试。
type tokenRepository struct {
	inserted *entity.ProjectToken
}

// Insert 保存签发行副本供断言。
func (r *tokenRepository) Insert(_ context.Context, token *entity.ProjectToken) error {
	copy := *token
	r.inserted = &copy
	return nil
}

// List 返回空列表。
func (r *tokenRepository) List(context.Context, string) ([]entity.ProjectToken, error) {
	return nil, nil
}

// Revoke 在签发测试中不会调用。
func (r *tokenRepository) Revoke(context.Context, string, string) error {
	return nil
}

// TestIssueCreatesUnifiedClientKey 验证新签发接口不产生 scopes，旧签名也不会保存 scopes。
func TestIssueCreatesUnifiedClientKey(t *testing.T) {
	repository := &tokenRepository{}
	service := NewService(repository)
	issued, err := service.IssueClient(t.Context(), "workspace", "自动运行")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(issued.Secret, "pi_client_") {
		t.Fatal("新 Key 未使用统一客户格式")
	}
	if repository.inserted == nil || repository.inserted.ClientType != auth.ProjectTokenClientType {
		t.Fatal("签发行未保存显式客户类别")
	}
	if len(repository.inserted.Actions) != 0 || repository.inserted.Digest != auth.TokenDigest(issued.Secret) {
		t.Fatal("签发行不应保存 scopes，且必须只保存明文摘要")
	}
	if _, err := service.Issue(t.Context(), "workspace", "兼容调用", []string{"legacy:scope"}); err != nil || len(repository.inserted.Actions) != 0 {
		t.Fatal("旧签名必须保持可编译，且不能把 scopes 写入新 Key")
	}
}
