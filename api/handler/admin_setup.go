// 本文件只公开首次设置所需的布尔状态和受设置码保护的管理员初始化表单。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/account"
)

// SetupHandler 在未配置设置码的部署中仅返回普通登录状态。
type SetupHandler struct {
	service *account.SetupService
}

// NewSetupHandler 绑定部署者授权服务，不持有设置码或数据库连接。
func NewSetupHandler(service *account.SetupService) *SetupHandler {
	return &SetupHandler{service: service}
}

// Status 不返回设置码、账号、配置和部署地址。
func (h *SetupHandler) Status(w http.ResponseWriter, r *http.Request) {
	var status struct {
		Required bool `json:"required"`
	}
	if h != nil {
		required, err := h.service.Required(r.Context())
		if err != nil {
			Error(w, err)
			return
		}
		status.Required = required
	}
	Respond(w, http.StatusOK, status)
}

// Initialize 仅在迁移提交后返回成功，不发放会话，客户端继续走普通登录。
func (h *SetupHandler) Initialize(w http.ResponseWriter, r *http.Request) {
	var input account.SetupInput
	if err := readAccountInput(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	if err := h.service.Initialize(r.Context(), input); err != nil {
		Error(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
