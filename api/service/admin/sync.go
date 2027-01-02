// 本文件按管理员明确提供的连接逐项同步。相同内容不写入，不改变已有授权范围或启停状态。
package admin

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
)

// ConnectionInput 只包含本次需要同步的项目，空指针保留当前配置。
type ConnectionInput struct {
	Model     *modelconnection.Update
	LAS       *las.Credentials
	Recording *GrantInput
	Result    *GrantInput
}

// grantChange 指向本次复核的授权编号。新建时编号留空。
type grantChange struct {
	id    string
	input GrantInput
}

// matchGrant 仅允许按用途、空间和目录精确匹配。其他启用的结果根会破坏发布时的唯一性。
func matchGrant(grants []Grant, input GrantInput) (string, error) {
	var id string
	for _, g := range grants {
		if g.Purpose != input.Purpose {
			continue
		}
		if g.Bucket != input.Bucket || g.Prefix != input.Prefix {
			if g.Purpose == storage.Result && !g.Disabled {
				return "", domain.Problem("CONFLICT", "storage", "已有其他启用的结果根，请在平台管理核对")
			}
			continue
		}
		if id != "" || g.Disabled {
			return "", domain.Problem("CONFLICT", "storage", "七牛授权重复或已停用，请在平台管理核对")
		}
		id = g.ID
	}
	return id, nil
}

// grantChanges 写入前核对全部授权。存储密钥不能解密时保留原配置供管理员检查。
func (s *ConnectionService) grantChanges(ctx context.Context, input ConnectionInput) ([]grantChange, error) {
	if input.Recording == nil && input.Result == nil {
		return nil, nil
	}
	grants, err := s.ListGrants(ctx)
	if err != nil {
		return nil, err
	}
	var changes []grantChange
	for _, item := range []struct {
		purpose storage.Purpose
		value   *GrantInput
	}{
		{storage.Recording, input.Recording},
		{storage.Result, input.Result},
	} {
		if item.value == nil {
			continue
		}
		want := *item.value
		want.Purpose = item.purpose
		id, err := matchGrant(grants, want)
		if err != nil {
			return nil, err
		}
		if id != "" {
			got, err := s.GrantSettings(ctx, id)
			if err != nil {
				return nil, err
			}
			if got.CredentialsNeedUpdate {
				return nil, domain.Problem("CONFLICT", "storage", "七牛密钥无法读取，请核对网关密钥备份")
			}
			expected := kodo.ConnectionSettings{
				S3Endpoint:     want.S3Endpoint,
				DownloadDomain: kodo.NormalizeAccessDomain(want.DownloadDomain),
				AccessKey:      want.AccessKey,
				SecretKey:      want.SecretKey,
			}
			if got == expected {
				continue
			}
		}
		changes = append(changes, grantChange{id: id, input: want})
	}
	return changes, nil
}

// SyncConnections 复用平台管理的校验和加密保存流程，逐项提交。区域查询不占用数据库事务。
func (s *ConnectionService) SyncConnections(ctx context.Context, input ConnectionInput) error {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	logger := logging.FromContext(ctx).With("actor_id", actor.Subject, "workspace_id", actor.WorkspaceID)
	changes, err := s.grantChanges(ctx, input)
	if err != nil {
		return err
	}
	if want := input.Model; want != nil {
		got, err := s.ReadModel(ctx)
		if err != nil {
			return err
		}
		if got.APIKey != want.APIKey || got.BaseURL != want.BaseURL || got.DefaultModel != want.DefaultModel {
			if _, err := s.SaveModel(ctx, *want); err != nil {
				return err
			}
			logger.InfoContext(ctx, "configure.saved", "connection", "model")
		}
	}
	if want := input.LAS; want != nil {
		got, err := s.ReadLAS(ctx)
		if err != nil {
			return err
		}
		if got.APIKey != want.APIKey {
			if _, err := s.SaveLAS(ctx, *want); err != nil {
				return err
			}
			logger.InfoContext(ctx, "configure.saved", "connection", "las")
		}
	}
	for _, change := range changes {
		if err := s.SaveGrant(ctx, change.id, change.input); err != nil {
			return err
		}
		logger.InfoContext(ctx, "configure.saved", "connection", change.input.Purpose)
	}
	return nil
}
