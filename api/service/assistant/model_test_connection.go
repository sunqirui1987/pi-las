// 本文件把独立模型测试绑定到登记区域及当前平台连接，不复用助手会话。
package assistant

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/assistant/managedagents"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
)

// ConnectModelTest 仅允许原登记的官方区域，凭证只交给受限 TLS 适配器。
func (s *SettingsService) ConnectModelTest(ctx context.Context, config operator.InvocationConfig) (modeltest.Upstream, string, error) {
	connection, err := s.OperatorConnection(ctx)
	if err != nil {
		return nil, "", err
	}
	if config.BaseURL != connection.BaseURL || !OfficialOrigin(config.BaseURL) {
		return nil, "", domain.Problem("MANAGED_AGENTS_UNAVAILABLE", "", "请恢复此算子登记的七牛区域")
	}
	client := managedagents.NewClient(managedagents.Config{
		BaseURL: config.BaseURL, APIKey: connection.APIKey, AgentID: config.AgentID,
		Version: config.AgentVersion, EnvironmentID: config.EnvironmentID,
	})
	return client, connection.Revision, nil
}
