// 本文件接收客户令牌管理请求，不解析客户 Bearer 凭证。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/admin"
)

// ClientTokenHandler 向成员展示令牌列表，完整值限创建人和管理员。
type ClientTokenHandler struct {
	service *admin.ClientTokenService
}

// NewClientTokenHandler 注入令牌业务，不直接访问数据库。
func NewClientTokenHandler(service *admin.ClientTokenService) *ClientTokenHandler {
	return &ClientTokenHandler{service: service}
}

// List 只展示令牌元数据。
func (h *ClientTokenHandler) List(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.List(r.Context())
	respondResult(w, http.StatusOK, items, err)
}

// Issue 签发工作台服务令牌，成功时向创建人交付明文。
func (h *ClientTokenHandler) Issue(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	item, err := h.service.Issue(r.Context(), input.Name)
	respondResult(w, http.StatusCreated, item, err)
}

// Display 只响应同源工作台请求，禁止代理与浏览器缓存密钥。
func (h *ClientTokenHandler) Display(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	items, err := h.service.Display(r.Context(), r.PathValue("id"))
	respondResult(w, http.StatusOK, items, err)
}

// Restore 核验旧 Key，明文不进入日志与幂等回执。
func (h *ClientTokenHandler) Restore(w http.ResponseWriter, r *http.Request) {
	var form struct {
		Secret string `json:"secret"`
	}
	if err := ReadFormLimit(w, r, &form, 2048); err != nil {
		Error(w, err)
		return
	}
	err := h.service.Restore(r.Context(), r.PathValue("id"), form.Secret)
	respondResult(w, http.StatusNoContent, nil, err)
}

// Revoke 撤销工作台的指定令牌。
func (h *ClientTokenHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	err := h.service.Revoke(r.Context(), r.PathValue("id"))
	respondResult(w, http.StatusNoContent, nil, err)
}
