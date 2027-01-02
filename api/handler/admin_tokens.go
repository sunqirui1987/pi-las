// 本文件接收客户令牌管理请求，不解析客户 Bearer 凭证。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/admin"
)

// ClientTokenHandler 向工作台成员展示凭证，仅允许管理员签发和撤销。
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
		Days int    `json:"expires_in_days"`
	}
	input.Days = 90
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	item, err := h.service.Issue(r.Context(), input.Name, input.Days)
	respondResult(w, http.StatusCreated, item, err)
}

// Display 只响应同源工作台请求，禁止代理与浏览器缓存密钥。
func (h *ClientTokenHandler) Display(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	items, err := h.service.Display(r.Context(), r.PathValue("id"))
	respondResult(w, http.StatusOK, items, err)
}

// Revoke 撤销工作台的指定令牌。
func (h *ClientTokenHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	err := h.service.Revoke(r.Context(), r.PathValue("id"))
	respondResult(w, http.StatusNoContent, nil, err)
}
