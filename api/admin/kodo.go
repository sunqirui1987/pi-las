// 本文件管理工作台录制来源和结果存储，不提供对象读写接口。
package admin

import (
	"context"
	"net/http"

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

// grantSettings 仅供管理员配置弹窗回填地址、密钥对及是否需要重填。
type grantSettings struct {
	S3Endpoint            string `json:"s3_endpoint"`
	DownloadDomain        string `json:"download_domain"`
	AccessKey             string `json:"access_key"`
	SecretKey             string `json:"secret_key"`
	CredentialsNeedUpdate bool   `json:"credentials_need_update"`
}

// grantInput 仅在创建或替换连接时接收凭证。
type grantInput struct {
	Bucket         string          `json:"bucket"`
	Prefix         string          `json:"prefix"`
	Purpose        storage.Purpose `json:"purpose"`
	S3Endpoint     string          `json:"s3_endpoint"`
	DownloadDomain string          `json:"download_domain"`
	AccessKey      string          `json:"access_key"`
	SecretKey      string          `json:"secret_key"`
}

// listGrants 读取管理数据，不读取密文。
func (s *Service) listGrants(ctx context.Context, workspaceID string) ([]Grant, error) {
	rows, err := s.grants.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	result := make([]Grant, 0, len(rows))
	for _, row := range rows {
		result = append(result, Grant{
			ID: row.ID, Bucket: row.Bucket, Prefix: row.Prefix,
			Purpose: storage.Purpose(row.Purpose), Disabled: row.Disabled,
		})
	}
	return result, nil
}

// saveGrant 验证显式授权范围与各类存储路由，替换凭证时保留启停状态。
func (s *Service) saveGrant(ctx context.Context, workspaceID, id string, input grantInput) error {
	create := id == ""
	if create {
		id = domain.ID("kodo_")
	}
	grant := kodo.Connection{
		WorkspaceID:    workspaceID,
		Location:       storage.Location{ConnectionID: id, Bucket: input.Bucket, Prefix: input.Prefix},
		Purpose:        input.Purpose,
		S3Endpoint:     input.S3Endpoint,
		DownloadDomain: input.DownloadDomain,
		AccessKey:      input.AccessKey, SecretKey: input.SecretKey,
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

// listGrants 返回管理列表所需的连接元数据，不包含凭证。
func (h *settingsHandler) listGrants(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.listGrants(r.Context(), domain.WorkspaceID)
	respond(w, http.StatusOK, result, err)
}

// grantSettings 只回填当前管理员打开的连接，响应沿用统一的禁止缓存策略。
func (h *settingsHandler) grantSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	settings, err := h.service.grants.Settings(r.Context(), domain.WorkspaceID, r.PathValue("id"))
	respond(w, http.StatusOK, grantSettings{
		S3Endpoint:            settings.S3Endpoint,
		DownloadDomain:        settings.DownloadDomain,
		AccessKey:             settings.AccessKey,
		SecretKey:             settings.SecretKey,
		CredentialsNeedUpdate: settings.CredentialsNeedUpdate,
	}, err)
}

// saveGrant 保存新连接或替换指定连接，凭证不回显。
func (h *settingsHandler) saveGrant(w http.ResponseWriter, r *http.Request) {
	var input grantInput
	if !readForm(w, r, &input) {
		return
	}
	err := h.service.saveGrant(r.Context(), domain.WorkspaceID, r.PathValue("id"), input)
	respond(w, http.StatusNoContent, nil, err)
}

// grantStatus 启用或停用指定目录授权。
func (h *settingsHandler) grantStatus(w http.ResponseWriter, r *http.Request) {
	disabled, ok := readStatus(w, r)
	if !ok {
		return
	}
	err := h.service.grants.UpdateStatus(r.Context(), domain.WorkspaceID, r.PathValue("id"), disabled)
	respond(w, http.StatusNoContent, nil, err)
}
