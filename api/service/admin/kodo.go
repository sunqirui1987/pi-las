// 本文件管理录制来源和结果存储的授权，不提供对象读写接口。
package admin

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
)

// Grant 是管理列表可查看的连接范围和状态，不含凭证。
type Grant struct {
	ID       string          `json:"id"`
	Bucket   string          `json:"bucket"`
	Prefix   string          `json:"prefix"`
	Purpose  storage.Purpose `json:"purpose"`
	Disabled bool            `json:"disabled"`
}

// GrantInput 仅在创建或替换连接时接收凭证。
type GrantInput struct {
	Bucket         string          `json:"bucket"`
	Prefix         string          `json:"prefix"`
	Purpose        storage.Purpose `json:"purpose"`
	S3Endpoint     string          `json:"s3_endpoint"`
	DownloadDomain string          `json:"download_domain"`
	AccessKey      string          `json:"access_key"`
	SecretKey      string          `json:"secret_key"`
}

// ListGrants 读取管理数据，不读取密文。
func (s *ConnectionService) ListGrants(ctx context.Context) ([]Grant, error) {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.grants.List(ctx, actor.WorkspaceID)
	if err != nil {
		return nil, err
	}
	result := make([]Grant, 0, len(rows))
	for _, row := range rows {
		result = append(result, Grant{
			ID:       row.ID,
			Bucket:   row.Bucket,
			Prefix:   row.Prefix,
			Purpose:  storage.Purpose(row.Purpose),
			Disabled: row.Disabled,
		})
	}
	return result, nil
}

// SaveGrant 验证显式授权范围与各类存储路由，替换凭证时保留启停状态。
func (s *ConnectionService) SaveGrant(ctx context.Context, id string, input GrantInput) error {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	create := id == ""
	if create {
		id = domain.ID("kodo_")
	}
	grant := kodo.Connection{
		WorkspaceID: actor.WorkspaceID,
		Location: storage.Location{
			ConnectionID: id,
			Bucket:       input.Bucket,
			Prefix:       input.Prefix,
		},
		Purpose:        input.Purpose,
		S3Endpoint:     input.S3Endpoint,
		DownloadDomain: kodo.NormalizeAccessDomain(input.DownloadDomain),
		AccessKey:      input.AccessKey,
		SecretKey:      input.SecretKey,
	}
	if err := grant.ValidateLocation(); err != nil {
		return err
	}
	// 结果配置只校验并保存 S3 地址，不需要获取录制的列举和元信息路由。
	if grant.Purpose == storage.Recording {
		routes, err := s.regions.Resolve(ctx, grant.AccessKey, grant.Bucket)
		if err != nil {
			return err
		}
		grant.ListOrigin = routes.List
		grant.StatOrigin = routes.Stat
	}
	return s.grants.Save(ctx, grant, create)
}

// GrantSettings 只允许管理员读取本工作台指定连接的凭证。
func (s *ConnectionService) GrantSettings(ctx context.Context, id string) (kodo.ConnectionSettings, error) {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return kodo.ConnectionSettings{}, err
	}
	return s.grants.Settings(ctx, actor.WorkspaceID, id)
}

// SetGrantDisabled 在已认证的工作台内启停目录授权，不读取凭证。
func (s *ConnectionService) SetGrantDisabled(ctx context.Context, id string, disabled bool) error {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	return s.grants.UpdateStatus(ctx, actor.WorkspaceID, id, disabled)
}
