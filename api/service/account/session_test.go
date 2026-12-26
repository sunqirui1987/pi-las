package account

import (
	"slices"
	"testing"

	"github.com/sunqirui1987/pi-las/api/authz"
)

// TestWorkspaceIdentityIncludesRunAction 验证成员和管理员共用控制台运行能力。
func TestWorkspaceIdentityIncludesRunAction(t *testing.T) {
	for _, role := range []string{User, PlatformAdmin} {
		identity := WorkspaceIdentity(Profile{ID: role, Role: role})
		if !slices.Contains(identity.Actions, authz.RunWorkflow) {
			t.Fatalf("角色 %s 缺少工作流运行能力", role)
		}
		if slices.Contains(identity.Actions, authz.ExecuteClient) {
			t.Fatalf("角色 %s 不应获得客户 Bearer 能力", role)
		}
	}
}
