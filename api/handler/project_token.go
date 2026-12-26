package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/projecttoken"
)

// ProjectTokenHandler 只接受管理员会话，明文仅在签发响应出现。
type ProjectTokenHandler struct {
	service *projecttoken.Service
}

// NewProjectTokenHandler 注入令牌业务，不直接访问数据库。
func NewProjectTokenHandler(service *projecttoken.Service) *ProjectTokenHandler {
	return &ProjectTokenHandler{service: service}
}

// tokenProject 从管理员会话取共享范围，不接受请求指定归属。
func tokenProject(w http.ResponseWriter, r *http.Request) (string, bool) {
	identity, ok := auth.FromContext(r.Context())
	if !ok || identity.Kind != auth.ConsoleSession || identity.ProjectID != domain.WorkspaceID || identity.Role != account.PlatformAdmin {
		Error(w, domain.Problem("FORBIDDEN", "", "仅平台管理员可管理客户令牌"))
		return "", false
	}
	return identity.ProjectID, true
}

// List 返回令牌元数据，不返回可重放凭证。
func (h *ProjectTokenHandler) List(w http.ResponseWriter, r *http.Request) {
	project, ok := tokenProject(w, r)
	if !ok {
		return
	}
	items, err := h.service.List(r.Context(), project)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, items)
}

// Issue 签发工作台服务令牌，成功时交付一次明文。
func (h *ProjectTokenHandler) Issue(w http.ResponseWriter, r *http.Request) {
	project, ok := tokenProject(w, r)
	if !ok {
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	item, err := h.service.IssueClient(r.Context(), project, input.Name)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusCreated, item)
}

// Revoke 撤销工作台的指定令牌。
func (h *ProjectTokenHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	project, ok := tokenProject(w, r)
	if !ok {
		return
	}
	if err := h.service.Revoke(r.Context(), project, r.PathValue("id")); err != nil {
		Error(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
