// 本文件验证控制台账号映射到共享工作台时保留真实身份。
package account

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// TestWorkspaceIdentity 验证普通成员与管理员只有平台管理权限不同。
func TestWorkspaceIdentity(t *testing.T) {
	for _, role := range []string{Member, PlatformAdmin} {
		actor := WorkspaceIdentity(Profile{ID: "caller", Role: role})
		if actor.WorkspaceID != domain.WorkspaceID || actor.Subject != "caller" || actor.Kind != auth.ConsoleSession {
			t.Fatal("未正确保存操作人与工作台身份")
		}
		if actor.Admin != (role == PlatformAdmin) {
			t.Fatal("平台管理权限与账号不符")
		}
	}
}
