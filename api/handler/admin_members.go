// 本文件只处理管理员的成员列表、创建、改密和启停表单，普通登录使用账号接口。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/account"
)

// ListUsers 返回平台账号资料。
func (h *AccountHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.ListUsers(r.Context())
	respondResult(w, http.StatusOK, result, err)
}

// CreateUser 仅管理入口允许指定新用户角色，响应只返回公开资料。
func (h *AccountHandler) CreateUser(w http.ResponseWriter, r *http.Request) {
	var input struct {
		account.CreateInput
		Role string `json:"role"`
	}
	if err := readAccountInput(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	result, err := h.service.CreateUser(r.Context(), input.Role, input.CreateInput)
	respondResult(w, http.StatusCreated, result, err)
}

// ResetMemberPassword 只接收目标成员的新密码，保留发起操作的管理员会话。
func (h *AccountHandler) ResetMemberPassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Password string `json:"password"`
	}
	if err := readAccountInput(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	err := h.service.ResetMemberPassword(r.Context(), r.PathValue("user"), input.Password)
	respondResult(w, http.StatusNoContent, nil, err)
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
