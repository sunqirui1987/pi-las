// 本文件处理存储授权表单，凭证只通过指定连接的管理详情返回。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/admin"
)

// grantSettings 仅供管理员配置弹窗回填地址、密钥对及是否需要重填。
type grantSettings struct {
	S3Endpoint            string `json:"s3_endpoint"`
	DownloadDomain        string `json:"download_domain"`
	AccessKey             string `json:"access_key"`
	SecretKey             string `json:"secret_key"`
	CredentialsNeedUpdate bool   `json:"credentials_need_update"`
}

// ListGrants 返回管理列表所需的连接元数据，不包含凭证。
func (h *ConnectionHandler) ListGrants(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.ListGrants(r.Context())
	respondResult(w, http.StatusOK, result, err)
}

// GrantSettings 只回填当前管理员打开的连接，响应沿用统一的禁止缓存策略。
func (h *ConnectionHandler) GrantSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	settings, err := h.service.GrantSettings(r.Context(), r.PathValue("id"))
	respondResult(w, http.StatusOK, grantSettings{
		S3Endpoint:            settings.S3Endpoint,
		DownloadDomain:        settings.DownloadDomain,
		AccessKey:             settings.AccessKey,
		SecretKey:             settings.SecretKey,
		CredentialsNeedUpdate: settings.CredentialsNeedUpdate,
	}, err)
}

// SaveGrant 保存新连接或替换指定连接，凭证不回显。
func (h *ConnectionHandler) SaveGrant(w http.ResponseWriter, r *http.Request) {
	var input admin.GrantInput
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	err := h.service.SaveGrant(r.Context(), r.PathValue("id"), input)
	respondResult(w, http.StatusNoContent, nil, err)
}

// GrantStatus 启用或停用指定目录授权。
func (h *ConnectionHandler) GrantStatus(w http.ResponseWriter, r *http.Request) {
	disabled, ok := readStatus(w, r)
	if !ok {
		return
	}
	err := h.service.SetGrantDisabled(r.Context(), r.PathValue("id"), disabled)
	respondResult(w, http.StatusNoContent, nil, err)
}
