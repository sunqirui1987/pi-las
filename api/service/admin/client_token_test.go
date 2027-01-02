// 本文件验证客户令牌的签发范围、格式与摘要存储。
package admin

import (
	"context"
	"errors"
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

// Display 复用捕获的密文验证同一工作台成员可见范围。
func (r *tokenRepository) Display(context.Context, string, string) ([]entity.ClientToken, error) {
	return []entity.ClientToken{*r.inserted}, nil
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
	service, err := NewClientTokenService(repository, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithIdentity(t.Context(), auth.Identity{
		Subject:     "admin",
		WorkspaceID: domain.WorkspaceID,
		Admin:       true,
		Kind:        auth.ConsoleSession,
	})
	issued, err := service.Issue(ctx, "自动运行", 7)
	if err != nil {
		t.Fatal(err)
	}
	if !auth.IsClientKey(issued.Secret) || len(issued.Secret) != 41 {
		t.Fatal("新 Key 未使用统一客户格式")
	}
	if repository.inserted == nil || repository.inserted.WorkspaceID != domain.WorkspaceID {
		t.Fatal("签发行未保存工作台范围")
	}
	if len(repository.inserted.SecretCipher) == 0 || strings.Contains(string(repository.inserted.SecretCipher), issued.Secret) {
		t.Fatal("未保存独立密文")
	}
	list, err := service.Display(ctx, "")
	if err != nil || list[0].Secret != issued.Secret {
		t.Fatal("无法重新读取已签发凭证")
	}
	repository.inserted.SecretCipher[0] ^= 1
	list, err = service.Display(ctx, "")
	if err != nil || list[0].Secret != "" || list[0].State != "unavailable" {
		t.Fatal("损坏密文必须拒绝显示")
	}
	if repository.inserted.Digest != auth.TokenDigest(issued.Secret) {
		t.Fatal("签发行必须保存凭证摘要")
	}
}

// TestMemberCannotManageClientKeys 验证直接调用服务也无法绕过管理员检查。
func TestMemberCannotManageClientKeys(t *testing.T) {
	repo := &tokenRepository{}
	service, err := NewClientTokenService(repo, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithIdentity(t.Context(), auth.Identity{
		Subject: "member", WorkspaceID: domain.WorkspaceID, Kind: auth.ConsoleSession,
	})
	_, issueErr := service.Issue(ctx, "设备", 30)
	for _, err := range []error{issueErr, service.Revoke(ctx, "existing")} {
		var problem *domain.Error
		if !errors.As(err, &problem) || problem.Code != "FORBIDDEN" {
			t.Fatalf("成员管理 API Key 必须被拒绝，实际 %v", err)
		}
	}
	if repo.inserted != nil {
		t.Fatal("拒绝签发后仍写入了凭证")
	}
}
