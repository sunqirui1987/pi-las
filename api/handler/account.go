// 本文件管理控制台的独立登录凭证。
package handler

import (
	"net/http"
	"strings"

	"github.com/sunqirui1987/pi-las/api/service/account"
)

// AccountHandler 处理工作台 AuthKey，不直接读写数据库。
type AccountHandler struct {
	service *account.AccountService
}

// NewAccountHandler 装配账号服务，登录前由路由校验原点。
func NewAccountHandler(service *account.AccountService) *AccountHandler {
	return &AccountHandler{service: service}
}

// ChangePassword 校验本人当前密码，改密同时撤销全部登录凭证。
func (h *AccountHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CurrentPassword string `json:"current_password"`
		Password        string `json:"password"`
	}
	if err := readAccountInput(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	if err := h.service.ChangePassword(r.Context(), BearerToken(r), input.CurrentPassword, input.Password); err != nil {
		Error(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// Login 通过响应正文一次性交付 AuthKey，禁止缓存。
func (h *AccountHandler) Login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := readAccountInput(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	profile, key, err := h.service.Login(r.Context(), input.Email, input.Password)
	if err != nil {
		Error(w, err)
		return
	}
	RecordActor(w, account.WorkspaceIdentity(profile))
	Respond(w, http.StatusOK, struct {
		account.Profile
		account.LoginKey
	}{profile, key})
}

// ResolveSession 只接受在账号登录凭证表中有效的 AuthKey。
func (h *AccountHandler) ResolveSession(r *http.Request) (account.Profile, error) {
	return h.service.Current(r.Context(), BearerToken(r))
}

// Current 返回当前账号和角色，用于恢复浏览器工作台。
func (h *AccountHandler) Current(w http.ResponseWriter, r *http.Request) {
	profile, err := h.ResolveSession(r)
	if err != nil {
		Error(w, err)
		return
	}
	RecordActor(w, account.WorkspaceIdentity(profile))
	Respond(w, http.StatusOK, profile)
}

// Logout 仅撤销当前 AuthKey。
func (h *AccountHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Logout(r.Context(), BearerToken(r)); err != nil {
		Error(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// readAccountInput 在通用 JSON 校验之外限制小型账号表单为 4 KiB。
func readAccountInput(w http.ResponseWriter, r *http.Request, value any) error {
	r.Body = limitBody(w, r.Body, 4<<10)
	body, err := readJSON(w, r)
	if err != nil {
		return err
	}
	return decode(body, value)
}

// BearerToken 拒绝重复或格式无效的授权头。
func BearerToken(r *http.Request) string {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	parts := strings.Fields(values[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}
