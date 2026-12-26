// 本文件处理平台管理员的算子编辑和删除，不改变既有运行使用的版本。
package operator

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// EditConfig 只回显可编辑字段，不返回七牛绑定标识或凭证。
type EditConfig struct {
	BaseURL string `json:"base_url,omitempty"`
	ModelID string `json:"model_id,omitempty"`
	Prompt  string `json:"prompt,omitempty"`
}

// EditInput 携带显式基准版本；两个类别的字段互斥。
type EditInput struct {
	BaseVersion string `json:"base_version"`
	Name        string `json:"name"`
	EditConfig
}

// EditAPI 重新校验普通算子的地址，并将有效变更写成未开放的新版本。
func (s *Registry) EditAPI(ctx context.Context, id string, input EditInput) (Version, error) {
	identity, err := PlatformIdentity(ctx)
	if err != nil {
		return Version{}, err
	}
	if input.BaseVersion == "" || input.ModelID != "" || input.Prompt != "" {
		return Version{}, invalidEdit()
	}
	input.Name = strings.TrimSpace(input.Name)
	if !validOperatorName(input.Name) {
		return Version{}, domain.Problem("INVALID_INPUT", "name", "请填写有效的算子名称")
	}
	endpoint, err := parseBaseURL(input.BaseURL)
	if err != nil {
		return Version{}, err
	}
	settings := Registration{Name: input.Name, BaseURL: endpoint.String()}
	return s.repository.EditAPIVersion(ctx, domain.WorkspaceID, identity.Subject, id, input.BaseVersion, settings)
}

// EditManaged 复用分阶段预约；变更后创建新的固定 Agent 和云环境。
func (s *Registry) EditManaged(ctx context.Context, id string, input EditInput, key string) (Version, error) {
	if input.BaseVersion == "" || input.BaseURL != "" {
		return Version{}, invalidEdit()
	}
	settings := ManagedRegistration{Name: input.Name, ModelID: input.ModelID, Prompt: input.Prompt}
	return s.registerManaged(ctx, id, input.BaseVersion, settings, key)
}

// Delete 仅允许管理员删除仍匹配所确认版本的登记。
func (s *Registry) Delete(ctx context.Context, id, base string) error {
	if _, err := PlatformIdentity(ctx); err != nil {
		return err
	}
	if base == "" {
		return invalidEdit()
	}
	return s.repository.DeleteOperator(ctx, domain.WorkspaceID, id, base)
}

// invalidEdit 提示客户端按当前版本和类型提交表单。
func invalidEdit() error {
	return domain.Problem("INVALID_INPUT", "base_version", "请选择当前算子版本和对应的编辑字段")
}
