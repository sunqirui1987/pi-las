package admin

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
)

// settingsHandler 解析请求表单并投影响应，不访问数据库。
type settingsHandler struct{ service *Service }

// listUsers 返回平台账号资料。
func (h *settingsHandler) listUsers(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.accounts.ListUsers(r.Context())
	respond(w, http.StatusOK, result, err)
}

// issueInvitation 仅返回本次邀请凭证，管理员无需设置成员密码。
func (h *settingsHandler) issueInvitation(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email string `json:"email"`
	}
	if !readForm(w, r, &input) {
		return
	}
	result, err := h.service.accounts.IssueInvitation(r.Context(), input.Email)
	respond(w, http.StatusCreated, result, err)
}

// userStatus 更新普通账号状态，停用时同时撤销会话。
func (h *settingsHandler) userStatus(w http.ResponseWriter, r *http.Request) {
	disabled, ok := readStatus(w, r)
	if !ok {
		return
	}
	err := h.service.accounts.SetUserDisabled(r.Context(), r.PathValue("user"), disabled)
	respond(w, http.StatusNoContent, nil, err)
}

// readStatus 区分缺少状态与显式启用。
func readStatus(w http.ResponseWriter, r *http.Request) (bool, bool) {
	var input struct {
		Disabled *bool `json:"disabled"`
	}
	if !readForm(w, r, &input) {
		return false, false
	}
	if input.Disabled == nil {
		handler.Error(w, domain.Problem("INVALID_INPUT", "disabled", "请指定启用或停用状态"))
		return false, false
	}
	return *input.Disabled, true
}

// readForm 校验小型 JSON 表单，失败时发送安全错误。
func readForm(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := handler.ReadForm(w, r, target); err != nil {
		handler.Error(w, err)
		return false
	}
	return true
}

// respond 在成功时写入投影或空响应，失败时统一映射领域错误。
func respond(w http.ResponseWriter, status int, result any, err error) {
	if err != nil {
		handler.Error(w, err)
		return
	}
	if status == http.StatusNoContent {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		return
	}
	handler.Respond(w, status, result)
}
