// 本文件仅通过管理员配置接口回填模型与 LAS 密钥。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// ConnectionHandler 接收管理员提交的连接表单并限制凭证的响应范围。
type ConnectionHandler struct {
	service *admin.ConnectionService
}

// NewConnectionHandler 注入只管理工作台连接的服务。
func NewConnectionHandler(service *admin.ConnectionService) *ConnectionHandler {
	return &ConnectionHandler{service: service}
}

// modelConnectionResponse 仅用于管理员配置页回填连接与凭证。
type modelConnectionResponse struct {
	BaseURL      string `json:"base_url"`
	APIKey       string `json:"api_key"`
	Configured   bool   `json:"configured"`
	DefaultModel string `json:"default_model"`
}

// modelConnectionRequest 是管理员提交的接口地址、密钥和模型预填偏好。
type modelConnectionRequest struct {
	BaseURL      string `json:"base_url"`
	APIKey       string `json:"api_key"`
	DefaultModel string `json:"default_model"`
}

// ReadModelConnection 仅向同源管理界面返回可回填的连接配置，统一响应禁止缓存。
func (h *ConnectionHandler) ReadModelConnection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	result, err := h.service.ReadModel(r.Context())
	respondResult(w, http.StatusOK, modelConnectionResponse(result), err)
}

// SaveModelConnection 更新加密连接，向同源管理界面回填已保存的值。
func (h *ConnectionHandler) SaveModelConnection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	var input modelConnectionRequest
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	result, err := h.service.SaveModel(r.Context(), modelconnection.Update(input))
	respondResult(w, http.StatusOK, modelConnectionResponse(result), err)
}

// lasRequest 仅接受密钥，不允许从管理端覆盖目标地域或地址。
type lasRequest struct {
	APIKey string `json:"las_default_api_key"`
}

// lasResponse 仅向管理员表单回填当前工作台的密钥。
type lasResponse struct {
	Configured bool   `json:"configured"`
	APIKey     string `json:"las_default_api_key"`
}

// ReadLASConnection 返回管理员可查看的密钥，统一 JSON 响应禁止缓存。
func (h *ConnectionHandler) ReadLASConnection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	settings, err := h.service.ReadLAS(r.Context())
	respondResult(w, http.StatusOK, lasResponse(settings), err)
}

// SaveLASConnection 解析管理表单，保存时不调用 LAS。
func (h *ConnectionHandler) SaveLASConnection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	var input lasRequest
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	settings, err := h.service.SaveLAS(r.Context(), las.Credentials(input))
	respondResult(w, http.StatusOK, lasResponse(settings), err)
}
