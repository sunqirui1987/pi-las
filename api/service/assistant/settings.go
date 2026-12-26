// Package assistant 管理画布助手的连接、工具和候选，不启动工作流。
package assistant

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// Settings 是平台管理员可查看的配置，不含凭证。
type Settings struct {
	Ready         bool   `json:"-"`
	Configured    bool   `json:"configured"`
	BaseURL       string `json:"base_url"`
	AgentID       string `json:"-"`
	Version       int    `json:"-"`
	EnvironmentID string `json:"-"`
}

// Connection 只在服务器内使用，版本变化会使旧对话失效。
type Connection struct {
	Settings
	APIKey   string `json:"-"`
	Revision string `json:"-"`
}

// SettingsInput 接收完整非密钥配置；省略 API Key 时保留当前凭证。
type SettingsInput struct {
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
}

// SettingsRepository 只在调用七牛时解密平台凭证。
type SettingsRepository interface {
	// Settings 返回脱敏的平台连接状态，可检查本机是否仍能解密已保存的凭证。
	Settings(context.Context) (Settings, error)
	// SaveSettings 原子保存平台连接；缺省密钥只可在原点未变时沿用。
	SaveSettings(context.Context, SettingsInput) (Settings, error)
	// Connection 解密并返回仅供服务端使用的连接；配置缺失或解密失败时返回错误。
	Connection(context.Context) (Connection, error)
}

// SettingsService 验证平台配置；HTTP 层负责限制平台管理员身份。
type SettingsService struct {
	repository SettingsRepository
}

// NewSettingsService 使用已装配的共享仓储。
func NewSettingsService(repository SettingsRepository) *SettingsService {
	return &SettingsService{repository: repository}
}

// Read 返回设置表单所需的脱敏状态。
func (s *SettingsService) Read(ctx context.Context) (Settings, error) {
	return s.repository.Settings(ctx)
}

// Save 更新官方区域连接，不配置或创建智能体。
func (s *SettingsService) Save(ctx context.Context, input SettingsInput) (Settings, error) {
	input.BaseURL = strings.TrimSuffix(strings.TrimSpace(input.BaseURL), "/")
	input.APIKey = strings.TrimSpace(input.APIKey)
	if !OfficialOrigin(input.BaseURL) {
		return Settings{}, domain.Problem("INVALID_INPUT", "base_url", "请填写七牛AI智能体官方区域地址，不含路径或参数")
	}
	if len(input.APIKey) > 4096 || strings.ContainsAny(input.APIKey, " \t\r\n") {
		return Settings{}, domain.Problem("INVALID_INPUT", "api_key", "AGENTAPI_API_KEY 格式无效")
	}
	return s.repository.SaveSettings(ctx, input)
}

// OperatorConnection 一次读取平台区域与凭证，不读取用户指定连接。
func (s *SettingsService) OperatorConnection(ctx context.Context) (Connection, error) {
	connection, err := s.repository.Connection(ctx)
	if err != nil {
		if problem, ok := err.(*domain.Error); ok && problem.Code == "ASSISTANT_UNAVAILABLE" {
			return Connection{}, domain.Problem("INVALID_INPUT", "managed_agents", "请先保存可用的AI智能体平台配置")
		}
		return Connection{}, err
	}
	if !OfficialOrigin(connection.BaseURL) {
		return Connection{}, domain.Problem("INVALID_INPUT", "managed_agents", "创建算子 Agent 需要七牛官方区域地址")
	}
	return connection, nil
}

// OfficialOrigin 只识别七牛文档公布的区域原点，防止外发至非七牛地址。
func OfficialOrigin(value string) bool {
	return value == "https://agent.qiniuapi.com" || value == "https://agent.sufyapi.com"
}

// Unavailable 引导用户联系平台管理员，不向项目成员透露连接资料。
func Unavailable() error {
	return domain.Problem("ASSISTANT_UNAVAILABLE", "", "当前未启用画布助手")
}
