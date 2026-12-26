package admin

// 本文件只暴露全平台的助手配置，不授予工作流访问权。
import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/assistant"
)

// RegisterAssistant 注册平台管理员的AI智能体配置接口。
func RegisterAssistant(mux *http.ServeMux, service *assistant.SettingsService, protect func(http.HandlerFunc) http.Handler) {
	h := &assistantSettingsHandler{service: service}
	mux.Handle("GET /internal/admin/managed-agents", protect(h.read))
	mux.Handle("PUT /internal/admin/managed-agents", protect(h.save))
}

// assistantSettingsHandler 在服务边界映射脱敏管理资料。
type assistantSettingsHandler struct {
	service *assistant.SettingsService
}

// read 返回不含 API Key 的平台设置。
func (h *assistantSettingsHandler) read(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.Read(r.Context())
	respond(w, http.StatusOK, result, err)
}

// save 保存平台设置，密钥只存在于写请求。
func (h *assistantSettingsHandler) save(w http.ResponseWriter, r *http.Request) {
	var input assistant.SettingsInput
	if !readForm(w, r, &input) {
		return
	}
	result, err := h.service.Save(r.Context(), input)
	respond(w, http.StatusOK, result, err)
}
