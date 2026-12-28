// Package authz 将已认证身份转换为特定动作的工作空间范围。
package authz

import (
	"context"
	"slices"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
)

const (
	// ExecuteClient 表示统一客户运行能力，不授予控制台编辑或平台配置权限。
	ExecuteClient = "client:execute"
	// ReadOperator 允许读取公开算子版本。
	ReadOperator = "operator:read"
	// ReadDataset 允许查看工作台数据集及其获准目录中的样本。
	ReadDataset = "dataset:read"
	// RegisterDataset 允许维护共享数据集登记。
	RegisterDataset = "dataset:register"
	// ManageWorkflow 允许成员使用共享流程，具体草稿与回执范围由业务检查。
	ManageWorkflow = "workflow:use"
)

// Require 仅使用已认证工作台，具体资源再由服务用工作台复合条件查询。
func Require(ctx context.Context, action string) (auth.Identity, error) {
	identity, ok := auth.FromContext(ctx)
	if !ok {
		return auth.Identity{}, domain.Problem("UNAUTHENTICATED", "", "请提供有效的访问凭证")
	}
	if identity.Kind == auth.ClientToken {
		if action == ExecuteClient && slices.Contains(identity.Actions, ExecuteClient) {
			return identity, nil
		}
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "当前身份没有执行此操作的权限")
	}
	if identity.Kind != auth.ClientToken && slices.Contains(identity.Actions, action) {
		return identity, nil
	}
	return auth.Identity{}, domain.Problem("FORBIDDEN", "", "当前身份没有执行此操作的权限")
}
