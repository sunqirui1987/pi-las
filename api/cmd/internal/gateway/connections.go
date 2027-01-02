// 本文件复用网关的密钥和连接仓储，配置命令不启动监听或任务执行器。
package gateway

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
)

// connections 保存本次装配使用的工作台连接仓储和独立令牌密钥。
type connections struct {
	clientKey []byte
	models    *store.ModelConnectionRepository
	lake      *store.LASConnectionRepository
	grants    *store.KodoRepository
}

// service 为网关与显式配置命令使用相同的区域解析与权限策略。
func (c *connections) service() *admin.ConnectionService {
	return admin.NewConnectionService(c.grants, c.models, c.lake, kodo.NewRegionResolver())
}

// OpenAdminConnections 仅在配置命令完成管理员验证后准备网关私有目录。
func OpenAdminConnections(ctx context.Context, configPath string, database *store.Database) (*admin.ConnectionService, error) {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	conn, err := openConnections(configPath, database)
	if err != nil {
		return nil, err
	}
	return conn.service(), nil
}

// openConnections 先验证并安装整套凭证密钥，任何缺失或损坏都沿用网关的拒绝规则。
func openConnections(configPath string, database *store.Database) (*connections, error) {
	clientKey, err := credentialKey(configPath, clientKeyFile)
	if err != nil {
		return nil, gatewayFailure(err, "load_client_key", "credential_key_unavailable", err.Error())
	}
	modelKey, err := credentialKey(configPath, modelConnectionKeyFile)
	if err != nil {
		return nil, gatewayFailure(err, "load_model_key", "credential_key_unavailable", err.Error())
	}
	modelConnections, err := store.NewModelConnectionRepository(database, modelKey)
	if err != nil {
		return nil, gatewayFailure(err, "configure_model_repository", "assembly_failed", "")
	}
	lakeKey, err := credentialKey(configPath, lasConnectionKeyFile)
	if err != nil {
		return nil, gatewayFailure(err, "load_las_key", "credential_key_unavailable", err.Error())
	}
	lake, err := store.NewLASConnectionRepository(database, lakeKey)
	if err != nil {
		return nil, gatewayFailure(err, "configure_las_repository", "assembly_failed", "")
	}
	kodoKey, err := credentialKey(configPath, kodoKeyFile)
	if err != nil {
		return nil, gatewayFailure(err, "load_storage_key", "credential_key_unavailable", err.Error())
	}
	if err := sealCredentialKeys(configPath); err != nil {
		return nil, gatewayFailure(err, "seal_keys", "credential_key_unavailable", err.Error())
	}
	grants, err := store.NewKodoRepository(database, kodoKey)
	if err != nil {
		return nil, gatewayFailure(err, "configure_storage_repository", "assembly_failed", "")
	}
	return &connections{
		clientKey: clientKey,
		models:    modelConnections,
		lake:      lake,
		grants:    grants,
	}, nil
}
