// 本文件只处理管理员的成员列表、邀请和停用表单，普通登录使用账号接口。
package handler

import "net/http"

// ListUsers 返回平台账号资料。
func (h *AccountHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.ListUsers(r.Context())
	respondResult(w, http.StatusOK, result, err)
}

// IssueInvitation 仅返回本次邀请凭证，管理员无需设置成员密码。
func (h *AccountHandler) IssueInvitation(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email string `json:"email"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	result, err := h.service.IssueInvitation(r.Context(), input.Email)
	respondResult(w, http.StatusCreated, result, err)
}

// UserStatus 更新普通账号状态，停用时同时撤销会话。
func (h *AccountHandler) UserStatus(w http.ResponseWriter, r *http.Request) {
	disabled, ok := readStatus(w, r)
	if !ok {
		return
	}
	err := h.service.SetUserDisabled(r.Context(), r.PathValue("user"), disabled)
	respondResult(w, http.StatusNoContent, nil, err)
}
