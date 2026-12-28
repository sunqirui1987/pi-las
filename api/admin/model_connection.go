// 本文件管理共享工作台的模型连接，模型 ID 仅供算子示例预填。
package admin

import (
	"context"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// modelConnectionResponse 仅用于管理员配置页回填连接与凭证。
type modelConnectionResponse struct {
	BaseURL      string `json:"base_url"`
	APIKey       string `json:"api_key"`
	Configured   bool   `json:"configured"`
	DefaultModel string `json:"default_model"`
}

// modelConnectionRequest 是管理员提交的接口地址、密钥和模型预填偏好。
type modelConnectionRequest struct {
	BaseURL      string `json:"base_url"`
	APIKey       string `json:"api_key"`
	DefaultModel string `json:"default_model"`
}

// ModelConnections 保存共享空间的连接设置。
type ModelConnections interface {
	// Read 返回指定工作台的可编辑配置及已保存的密钥。
	Read(context.Context, string) (modelconnection.Settings, error)
	// Save 替换指定工作台的连接，同地址才可留空保留密钥。
	Save(context.Context, string, modelconnection.Update) (modelconnection.Settings, error)
}

// readModelConnection 仅向同源管理界面返回可回填的连接配置，统一响应禁止缓存。
func (h *settingsHandler) readModelConnection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	result, err := h.service.readConnection(r.Context())
	respond(w, http.StatusOK, modelConnectionResponse(result), err)
}

// saveModelConnection 更新加密连接，向同源管理界面回填已保存的值。
func (h *settingsHandler) saveModelConnection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	var input modelConnectionRequest
	if !readForm(w, r, &input) {
		return
	}
	result, err := h.service.saveConnection(r.Context(), modelconnection.Update(input))
	respond(w, http.StatusOK, modelConnectionResponse(result), err)
}

// readConnection 只允许当前工作台管理员查看连接。
func (s *Service) readConnection(ctx context.Context) (modelconnection.Settings, error) {
	workspace, err := modelSettingsWorkspace(ctx)
	if err != nil {
		return modelconnection.Settings{}, err
	}
	return s.models.Read(ctx, workspace)
}

// saveConnection 校验公网 HTTPS 前缀和密钥，保存时不请求外部接口。
func (s *Service) saveConnection(ctx context.Context, input modelconnection.Update) (modelconnection.Settings, error) {
	workspace, err := modelSettingsWorkspace(ctx)
	if err != nil {
		return modelconnection.Settings{}, err
	}
	baseURL, err := modelconnection.SettingsBaseURL(input.BaseURL)
	if err != nil {
		return modelconnection.Settings{}, err
	}
	input.BaseURL = baseURL
	input.APIKey = strings.TrimSpace(input.APIKey)
	if len(input.APIKey) > 4096 || strings.ContainsFunc(input.APIKey, unicode.IsSpace) || strings.ContainsFunc(input.APIKey, unicode.IsControl) {
		return modelconnection.Settings{}, domain.Problem("INVALID_INPUT", "api_key", "请填写有效的模型 API Key")
	}
	input.DefaultModel = strings.TrimSpace(input.DefaultModel)
	if utf8.RuneCountInString(input.DefaultModel) > 128 || strings.ContainsFunc(input.DefaultModel, unicode.IsControl) || input.DefaultModel == operator.ExampleModelPlaceholder {
		return modelconnection.Settings{}, domain.Problem("INVALID_INPUT", "default_model", "请填写有效的模型 ID，最多 128 个字符")
	}
	return s.models.Save(ctx, workspace, input)
}

// modelSettingsWorkspace 验证管理员会话并返回专用资源范围。
func modelSettingsWorkspace(ctx context.Context) (string, error) {
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.Kind != auth.ConsoleSession || identity.WorkspaceID != domain.WorkspaceID || identity.Role != account.PlatformAdmin || identity.Subject == "" {
		return "", domain.Problem("FORBIDDEN", "", "仅平台管理员可配置模型连接")
	}
	return identity.WorkspaceID, nil
}
