package projecttoken

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// Repository 持久化统一客户 API Key 的摘要和类别。
type Repository interface {
	// Insert 保存客户令牌摘要和类型，明文由签发方在提交成功后单次返回。
	Insert(context.Context, *entity.ProjectToken) error
	// List 查询当前范围的令牌元数据，不读取摘要。
	List(context.Context, string) ([]entity.ProjectToken, error)
	// Revoke 删除指定范围内的令牌凭证，后续认证不再接受该令牌。
	Revoke(context.Context, string, string) error
}

// Service 管理令牌的签发与撤销，不替代项目成员授权。
type Service struct {
	tokens Repository
}

// NewService 复用 Bearer 认证查询使用的令牌仓储。
func NewService(tokens Repository) *Service {
	return &Service{tokens: tokens}
}
