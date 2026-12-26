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
	// ReadWorkflow 允许读取项目中的工作流。
	ReadWorkflow = "workflow:read"
	// EditWorkflow 允许新建和修改项目草稿。
	EditWorkflow = "workflow:edit"
	// PublishWorkflow 允许创建不可变版本。
	PublishWorkflow = "workflow:publish"
	// RunWorkflow 允许控制台成员和管理员运行工作流并查看运行。
	RunWorkflow = "workflow:run"
	// ReadOperator 允许读取公开算子版本。
	ReadOperator = "operator:read"
	// ReadDataset 允许查看项目数据集及其获准目录中的样本。
	ReadDataset = "dataset:read"
	// RegisterDataset 允许维护共享数据集登记。
	RegisterDataset = "dataset:register"
)

// Require 仅使用已认证项目，具体资源再由服务用项目复合条件查询。
func Require(ctx context.Context, action string) (auth.Identity, error) {
	identity, ok := auth.FromContext(ctx)
	if !ok {
		return auth.Identity{}, domain.Problem("UNAUTHENTICATED", "", "请提供有效的访问凭证")
	}
	if identity.Kind == auth.ProjectToken {
		if action == ExecuteClient && slices.Contains(identity.Actions, ExecuteClient) {
			return identity, nil
		}
		if internalRead(action) && slices.Contains(identity.Actions, action) {
			return identity, nil
		}
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "当前身份没有执行此操作的权限")
	}
	if identity.Kind != auth.ProjectToken && slices.Contains(identity.Actions, action) {
		return identity, nil
	}
	return auth.Identity{}, domain.Problem("FORBIDDEN", "", "当前身份没有执行此操作的权限")
}

// internalRead 只允许执行链显式注入工作流和数据集读取，不扩大 Bearer 自身能力。
func internalRead(action string) bool {
	switch action {
	case ReadWorkflow, ReadDataset:
		return true
	default:
		return false
	}
}
