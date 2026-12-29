// 本文件校验共享模型连接，默认模型仅供算子示例预填。
package admin

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// ModelConnections 保存共享空间的连接设置。
type ModelConnections interface {
	// Read 返回指定工作台的可编辑配置及已保存的密钥。
	Read(context.Context, string) (modelconnection.Settings, error)
	// Save 替换指定工作台的连接，同地址才可留空保留密钥。
	Save(context.Context, string, modelconnection.Update) (modelconnection.Settings, error)
}

// ReadModel 只允许当前工作台管理员查看连接。
func (s *ConnectionService) ReadModel(ctx context.Context) (modelconnection.Settings, error) {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return modelconnection.Settings{}, err
	}
	return s.models.Read(ctx, actor.WorkspaceID)
}

// SaveModel 校验公网 HTTPS 前缀和密钥，保存时不请求外部接口。
func (s *ConnectionService) SaveModel(ctx context.Context, input modelconnection.Update) (modelconnection.Settings, error) {
	actor, err := auth.RequireAdmin(ctx)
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
	return s.models.Save(ctx, actor.WorkspaceID, input)
}
