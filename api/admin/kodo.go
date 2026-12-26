package admin

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// Grant 是管理站可查看的连接范围和路由，不含凭证。
type Grant struct {
	AutomationRead bool   `json:"automation_read"`
	ResultOnly     bool   `json:"result_only"`
	ID             string `json:"id"`
	Bucket         string `json:"bucket"`
	Prefix         string `json:"prefix"`
	DownloadOrigin string `json:"download_origin"`
	Disabled       bool   `json:"disabled"`
}

// grantInput 仅在创建或替换连接时接收凭证。
type grantInput struct {
	ResultOnly     bool   `json:"result_only"`
	Bucket         string `json:"bucket"`
	Prefix         string `json:"prefix"`
	DownloadOrigin string `json:"download_origin"`
	AccessKey      string `json:"access_key"`
	SecretKey      string `json:"secret_key"`
}

// listGrants 读取管理数据，不读取密文。
func (s *Service) listGrants(ctx context.Context, project string) ([]Grant, error) {
	rows, err := s.grants.List(ctx, project)
	if err != nil {
		return nil, err
	}
	result := make([]Grant, 0, len(rows))
	for _, row := range rows {
		result = append(result, Grant{
			ID: row.ID, Bucket: row.Bucket, Prefix: row.Prefix,
			DownloadOrigin: row.DownloadOrigin,
			Disabled:       row.Disabled, AutomationRead: row.AutomationRead, ResultOnly: row.ResultOnly,
		})
	}
	return result, nil
}

// saveGrant 验证显式授权范围与 HTTPS 路由，替换凭证时保留启停状态。
func (s *Service) saveGrant(ctx context.Context, project, id string, input grantInput) error {
	create := id == ""
	if create {
		id = domain.ID("kodo_")
	}
	grant := kodo.Connection{
		Project:        project,
		Location:       kodo.Location{ConnectionID: id, Bucket: input.Bucket, Prefix: input.Prefix},
		DownloadOrigin: input.DownloadOrigin,
		AccessKey:      input.AccessKey, SecretKey: input.SecretKey,
		ResultOnly: input.ResultOnly,
	}
	if err := grant.ValidateLocation(); err != nil {
		return err
	}
	routes, err := s.regions.Resolve(ctx, grant.AccessKey, grant.Bucket, grant.ResultOnly)
	if err != nil {
		return err
	}
	grant.ListOrigin, grant.StatOrigin, grant.UploadOrigin = routes.List, routes.Stat, routes.Upload
	if err := grant.Validate(); err != nil {
		return err
	}
	return s.grants.Save(ctx, grant, create)
}

// listGrants 返回可编辑的连接元数据。
func (h *settingsHandler) listGrants(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.listGrants(r.Context(), domain.WorkspaceID)
	respond(w, http.StatusOK, result, err)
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

// automationRead 设置客户 API 独立读取权限。
func (h *settingsHandler) automationRead(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Read *bool `json:"can_read"`
	}
	if !readForm(w, r, &input) {
		return
	}
	if input.Read == nil {
		respond(w, http.StatusNoContent, nil, domain.Problem("INVALID_INPUT", "can_read", "请选择是否允许自动化读取"))
		return
	}
	err := h.service.grants.SetAutomationRead(r.Context(), domain.WorkspaceID, r.PathValue("id"), *input.Read)
	respond(w, http.StatusNoContent, nil, err)
}
