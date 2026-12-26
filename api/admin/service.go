package admin

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// Grants 持久化授权范围及加密凭证。
type Grants interface {
	// SetAutomationRead 设置指定共享源的客户令牌读权限，不影响控制台读权限。
	SetAutomationRead(context.Context, string, string, bool) error
	// Save 按创建标记新增授权或更新现有路由及密文；更新时不可修改用途、空间与前缀。
	Save(context.Context, kodo.Connection, bool) error
	// List 返回管理列表所需的存储授权元数据，不读取凭证。
	List(context.Context, string) ([]entity.KodoConnection, error)
	// UpdateStatus 启停指定范围的授权，停用时无需解密凭证。
	UpdateStatus(context.Context, string, string, bool) error
}

// KodoRegions 解析已提交空间的服务路由，不持久化凭证。
type KodoRegions interface {
	// Resolve 使用 Access Key 和空间名查询主区域；仅在请求上传能力时解析上传端点。
	Resolve(context.Context, string, string, bool) (kodo.RegionRoutes, error)
}

// Service 提供管理业务，不依赖 HTTP 传输。
type Service struct {
	accounts  *account.AccountService
	grants    Grants
	operators *operator.Registry
	receipts  handler.Receipts
	regions   KodoRegions
}

// NewService 显式注入管理业务需要的依赖。
func NewService(accounts *account.AccountService, grants Grants, operators *operator.Registry, receipts handler.Receipts, regions KodoRegions) *Service {
	return &Service{accounts: accounts, grants: grants, operators: operators, receipts: receipts, regions: regions}
}
