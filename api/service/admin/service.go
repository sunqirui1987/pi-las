// Package admin 管理工作台外部连接和客户令牌，身份由认证上下文提供。
package admin

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
)

// Grants 持久化授权范围及加密凭证。
type Grants interface {
	// Settings 按工作台和连接标识读取编辑所需的下载地址及凭证。
	Settings(context.Context, string, string) (kodo.ConnectionSettings, error)
	// Save 按创建标记新增授权或更新现有路由及密文；更新时不可修改用途、空间与前缀。
	Save(context.Context, kodo.Connection, bool) error
	// List 返回管理列表所需的存储授权元数据，不读取凭证。
	List(context.Context, string) ([]entity.KodoConnection, error)
	// UpdateStatus 启停指定范围的授权，停用时无需解密凭证。
	UpdateStatus(context.Context, string, string, bool) error
}

// KodoRegions 解析已提交空间的服务路由，不持久化凭证。
type KodoRegions interface {
	// Resolve 使用 Access Key 和空间名查询主区域。
	Resolve(context.Context, string, string) (kodo.RegionRoutes, error)
}

// ConnectionService 管理工作台的存储和外部算子连接。
type ConnectionService struct {
	grants  Grants
	models  ModelConnections
	lake    LASConnections
	regions KodoRegions
}

// NewConnectionService 只接收连接仓储与录制源区域解析器。
func NewConnectionService(grants Grants, models ModelConnections, lake LASConnections, regions KodoRegions) *ConnectionService {
	return &ConnectionService{
		grants:  grants,
		models:  models,
		lake:    lake,
		regions: regions,
	}
}
