// 本文件仅向平台管理员回填当前工作台的火山数据湖凭证。
package admin

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// LASConnections 管理当前工作台的 LAS 密钥。
type LASConnections interface {
	// Read 读取管理员表单所需的密钥和配置状态。
	Read(context.Context, string) (las.Settings, error)
	// Save 原子更新非空密钥。
	Save(context.Context, string, las.Credentials) (las.Settings, error)
}

// ReadLAS 复核平台管理员的工作台范围。
func (s *ConnectionService) ReadLAS(ctx context.Context) (las.Settings, error) {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return las.Settings{}, err
	}
	return s.lake.Read(ctx, actor.WorkspaceID)
}

// SaveLAS 拒绝包含空白、控制符或非 ASCII 字符的外发密钥。
func (s *ConnectionService) SaveLAS(ctx context.Context, keys las.Credentials) (las.Settings, error) {
	actor, err := auth.RequireAdmin(ctx)
	if err != nil {
		return las.Settings{}, err
	}
	keys.APIKey = strings.TrimSpace(keys.APIKey)
	if keys.APIKey == "" || len(keys.APIKey) > 4096 || strings.ContainsFunc(keys.APIKey, func(c rune) bool {
		return c < '!' || c > '~'
	}) {
		return las.Settings{}, domain.Problem("INVALID_INPUT", "las_default_api_key", "请填写有效的火山数据湖 API Key")
	}
	return s.lake.Save(ctx, actor.WorkspaceID, keys)
}
