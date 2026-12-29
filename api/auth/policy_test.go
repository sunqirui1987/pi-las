// 本文件验证协作成员、平台设置与客户调用的身份边界。
package auth

import (
	"errors"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// TestCredentialBoundary 验证客户 Key 不能取得成员权限，管理员与成员使用相同工作台。
func TestCredentialBoundary(t *testing.T) {
	for _, test := range []struct {
		name   string
		actor  Identity
		member bool
		admin  bool
		client bool
	}{
		{name: "受邀成员", actor: Identity{Subject: "member", WorkspaceID: domain.WorkspaceID, Kind: ConsoleSession}, member: true},
		{name: "管理员", actor: Identity{Subject: "admin", WorkspaceID: domain.WorkspaceID, Kind: ConsoleSession, Admin: true}, member: true, admin: true},
		{name: "客户凭证不继承管理员权限", actor: Identity{Subject: "key", WorkspaceID: domain.WorkspaceID, Kind: APIKey, Admin: true}, client: true},
		{name: "其他工作台", actor: Identity{Subject: "admin", WorkspaceID: "other", Kind: ConsoleSession, Admin: true}},
		{name: "缺少操作人", actor: Identity{WorkspaceID: domain.WorkspaceID, Kind: ConsoleSession, Admin: true}},
		{name: "未知凭证", actor: Identity{Subject: "someone", WorkspaceID: domain.WorkspaceID}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := WithIdentity(t.Context(), test.actor)
			if _, err := RequireMember(ctx); (err == nil) != test.member {
				t.Fatal("成员权限不符", err)
			}
			if _, err := RequireAdmin(ctx); (err == nil) != test.admin {
				t.Fatal("平台设置权限不符", err)
			}
			if _, err := RequireAPIKey(ctx); (err == nil) != test.client {
				t.Fatal("客户接口权限不符", err)
			}
		})
	}
}

// TestMissingIdentity 验证缺少认证上下文时返回未登录。
func TestMissingIdentity(t *testing.T) {
	var problem *domain.Error
	if _, err := RequireMember(t.Context()); !errors.As(err, &problem) || problem.Code != "UNAUTHENTICATED" {
		t.Fatal("缺少调用方时必须要求认证", err)
	}
}
