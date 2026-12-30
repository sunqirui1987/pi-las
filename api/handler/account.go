// 本文件管理控制台会话请求与已校验原点对应的主机 Cookie。
package handler

import (
	"net/http"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/service/account"
)

// AccountHandler 处理会话 Cookie，不直接读写数据库。
type AccountHandler struct {
	service *account.AccountService
}

// NewAccountHandler 装配账号服务，登录和退出只在路由已校验原点后设置 Cookie。
func NewAccountHandler(service *account.AccountService) *AccountHandler {
	return &AccountHandler{service: service}
}

// ChangePassword 校验本人当前密码，只有数据库撤销会话成功后才清除 Cookie。
func (h *AccountHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CurrentPassword string `json:"current_password"`
		Password        string `json:"password"`
	}
	if err := readAccountInput(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	if err := h.service.ChangePassword(r.Context(), h.sessionCookie(r), input.CurrentPassword, input.Password); err != nil {
		Error(w, err)
		return
	}
	h.setCookie(w, r, "", -1)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// Login 校验凭证并以 HttpOnly Cookie 交付会话，响应体只含公开资料。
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
	h.setCookie(w, r, key, int(account.SessionLifetime.Seconds()))
	RecordActor(w, account.WorkspaceIdentity(profile))
	Respond(w, http.StatusOK, profile)
}

// ResolveSession 供认证中间件解析 Cookie，不接受 Bearer。
func (h *AccountHandler) ResolveSession(r *http.Request) (account.Profile, error) {
	return h.service.Current(r.Context(), h.sessionCookie(r))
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

// Logout 撤销当前摘要；失效 Cookie 也能清除，不影响其他登录。
func (h *AccountHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Logout(r.Context(), h.sessionCookie(r)); err != nil {
		Error(w, err)
		return
	}
	h.setCookie(w, r, "", -1)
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

// setCookie 使用仅对控制台 API 生效的主机 Cookie，退出沿用相同路径。
func (h *AccountHandler) setCookie(w http.ResponseWriter, r *http.Request, key string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    key,
		Path:     "/internal",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   strings.HasPrefix(r.Header.Get("Origin"), "https://"),
		SameSite: http.SameSiteLaxMode,
	})
}

// sessionCookie 拒绝多个同名 Cookie，避免出现不确定的会话选择。
func (h *AccountHandler) sessionCookie(r *http.Request) string {
	cookies := r.CookiesNamed(auth.SessionCookie)
	if len(cookies) != 1 {
		return ""
	}
	return cookies[0].Value
}
