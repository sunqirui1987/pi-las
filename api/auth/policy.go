// 本文件区分工作台会话和客户 API Key，只有平台设置需要额外判断管理员身份。
package auth

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// RequireMember 允许所有已登录成员协作，回执仍须按原操作人查询。
func RequireMember(ctx context.Context) (Identity, error) {
	return requireIdentity(ctx, ConsoleSession)
}

// RequireAPIKey 仅允许通过客户凭证认证的请求调用客户接口。
func RequireAPIKey(ctx context.Context) (Identity, error) {
	return requireIdentity(ctx, APIKey)
}

// RequireAdmin 在成员身份上追加平台设置权限检查，客户凭证不能管理平台。
func RequireAdmin(ctx context.Context) (Identity, error) {
	actor, err := RequireMember(ctx)
	if err != nil {
		return Identity{}, err
	}
	if !actor.Admin {
		return Identity{}, domain.Problem("FORBIDDEN", "", "当前账号无权管理平台")
	}
	return actor, nil
}

// requireIdentity 核对服务端绑定的凭证类型、当前工作台和操作人或 Key 编号。
func requireIdentity(ctx context.Context, kind Kind) (Identity, error) {
	actor, ok := FromContext(ctx)
	if !ok {
		return Identity{}, domain.Problem("UNAUTHENTICATED", "", "请提供有效的访问凭证")
	}
	if actor.Kind != kind || actor.Subject == "" || actor.WorkspaceID != domain.WorkspaceID {
		return Identity{}, domain.Problem("FORBIDDEN", "", "当前身份无权访问此工作台接口")
	}
	return actor, nil
}
