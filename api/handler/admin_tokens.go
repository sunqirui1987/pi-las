// 本文件接收客户令牌管理请求，不解析客户 Bearer 凭证。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/admin"
)

// ClientTokenHandler 向成员展示令牌列表，明文仅在创建响应中出现。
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

// Issue 签发工作台服务令牌，成功时交付一次明文。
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

// Revoke 撤销工作台的指定令牌。
func (h *ClientTokenHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	err := h.service.Revoke(r.Context(), r.PathValue("id"))
	respondResult(w, http.StatusNoContent, nil, err)
}
