// 本文件复用平台AI智能体连接，为大模型算子只创建配置。
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/assistant/managedagents"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

const modelinkCatalog = "https://api.modelink.ai/v1/models"
const modelinkLimit = 4 << 20

// Provisioner 绑定唯一平台连接并读取公开 Modelink 目录，两者不共享凭证。
type Provisioner struct {
	settings *SettingsService
	http     *http.Client
}

// NewProvisioner 使用固定的公开模型地址、请求上限和重定向策略。
func NewProvisioner(settings *SettingsService) *Provisioner {
	return &Provisioner{settings: settings, http: &http.Client{Timeout: 8 * time.Second, CheckRedirect: rejectCatalogRedirect}}
}

// rejectCatalogRedirect 防止目录请求跟随上游跳转到未配置的地址。
func rejectCatalogRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// catalogEntry 只读取模型 ID 与公开可用状态，不投影其他供应商字段。
type catalogEntry struct {
	ID     string `json:"id"`
	Status string `json:"service_status"`
}

// Models 返回排序去重的可用模型 ID；请求不携带 MaaS API Key。
func (s *Provisioner) Models(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelinkCatalog, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, catalogUnavailable()
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, catalogUnavailable()
	}
	var result struct {
		Data []catalogEntry `json:"data"`
	}
	body := http.MaxBytesReader(nil, resp.Body, modelinkLimit)
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(&result); err != nil || result.Data == nil {
		return nil, catalogUnavailable()
	}
	var models = make([]string, 0, len(result.Data))
	for _, entry := range result.Data {
		if entry.Status == "available" && operator.ValidManagedModel(entry.ID) {
			models = append(models, entry.ID)
		}
	}
	slices.Sort(models)
	return slices.Compact(models), nil
}

// catalogUnavailable 返回可安全展示的模型目录错误。
func catalogUnavailable() error {
	return domain.Problem("MANAGED_AGENTS_UNAVAILABLE", "model_id", "暂时无法读取 Modelink 模型列表，请重试")
}

// Connect 读取加密连接并返回单次创建函数；调用前不发送密钥或提示词。
func (s *Provisioner) Connect(ctx context.Context) (operator.AgentConnection, error) {
	connection, err := s.settings.OperatorConnection(ctx)
	if err != nil {
		return operator.AgentConnection{}, err
	}
	client := managedagents.NewClient(managedagents.Config{BaseURL: connection.BaseURL, APIKey: connection.APIKey})
	return operator.AgentConnection{
		BaseURL: connection.BaseURL,
		CreateAgent: func(ctx context.Context, name, modelID, prompt string) (string, int, error) {
			result, err := client.CreateAgent(ctx, name, modelID, prompt)
			return result.ID, result.Version, provisionError(err)
		},
		CreateEnvironment: func(ctx context.Context, name string) (string, error) {
			id, err := client.CreateEnvironment(ctx, name)
			return id, provisionError(err)
		},
	}, nil
}

// provisionError 保留明确拒绝与未知结果的区分，不传递上游正文。
func provisionError(err error) error {
	if errors.Is(err, managedagents.ErrAgentRejected) {
		return operator.ErrProvisionRejected
	}
	return err
}
