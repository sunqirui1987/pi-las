// 本文件区分登记版本是否可见、是否具备测试所需的私有绑定。
package modeltest

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// Detail 投影登记版本与其真实数据集测试资格。
type Detail struct {
	Operator     operator.Version `json:"operator"`
	TestEligible bool             `json:"test_eligible"`
	ModelID      string           `json:"model_id,omitempty"`
}

// Detail 返回指定登记版本声明；普通 API 或缺少绑定的模型仍可查看。
func (s *Service) Detail(ctx context.Context, id, version string) (Detail, error) {
	identity, err := Identity(ctx)
	if err != nil {
		return Detail{}, err
	}
	item, err := s.directory.LookupVersion(ctx, identity.ProjectID, id, version)
	if err != nil {
		return Detail{}, err
	}
	config, eligible, err := s.testBinding(ctx, identity.ProjectID, id, version, item)
	detail := Detail{Operator: item, TestEligible: eligible}
	if eligible && operator.ValidManagedModel(config.ModelID) {
		detail.ModelID = config.ModelID
	}
	return detail, err
}

// invocation 在受理和恢复时要求精确版本有完整绑定；旧端口仍由目录拒绝。
func (s *Service) invocation(ctx context.Context, identity auth.Identity, id, version string) (operator.InvocationConfig, error) {
	item, err := s.directory.LookupVersion(ctx, identity.ProjectID, id, version)
	if err != nil {
		return operator.InvocationConfig{}, err
	}
	config, eligible, err := s.testBinding(ctx, identity.ProjectID, id, version, item)
	if err != nil {
		return operator.InvocationConfig{}, err
	}
	if !eligible {
		return operator.InvocationConfig{}, domain.Problem("CONFLICT", "operator_version", "此版本不支持数据集测试，请选择已完成模型绑定的新版大模型算子")
	}
	return config, nil
}

// testBinding 只为当前数据集模型版本查找绑定；缺少绑定不影响详情的可见性。
func (s *Service) testBinding(ctx context.Context, scope, id, version string, item operator.Version) (operator.InvocationConfig, bool, error) {
	if item.Category != operator.ManagedAgentCategory || !item.HasDatasetPorts() {
		return operator.InvocationConfig{}, false, nil
	}
	_, config, err := s.directory.Invocation(ctx, scope, id, version)
	if err != nil {
		var problem *domain.Error
		if errors.As(err, &problem) && problem.Code == "NOT_FOUND" {
			return operator.InvocationConfig{}, false, nil
		}
		return operator.InvocationConfig{}, false, err
	}
	return config, hasTestBinding(config), nil
}

// hasTestBinding 检查远端智能体、版本、环境和提示词是否完整固定。
func hasTestBinding(config operator.InvocationConfig) bool {
	return config.Kind == operator.ManagedAgentKind &&
		config.AgentID != "" && config.AgentVersion > 0 &&
		config.EnvironmentID != "" && config.Prompt != ""
}
