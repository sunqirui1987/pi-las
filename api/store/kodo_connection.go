// 本文件保存存储配置，并只向录制业务授权录制来源。
package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// KodoRepository 保存与解析工作台授权，凭证密文绑定工作台及授权 ID。
type KodoRepository struct {
	database *Database
	cipher   cipher.AEAD
}

// NewKodoRepository 必须收到稳定的 AES-256 密钥，不允许无密钥运行。
func NewKodoRepository(database *Database, key []byte) (*KodoRepository, error) {
	if len(key) != 32 {
		return nil, errors.New("存储凭证需要 32 字节加密密钥")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("无法初始化存储凭证加密")
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, errors.New("无法初始化存储凭证加密")
	}
	return &KodoRepository{database: database, cipher: aead}, nil
}

// KodoCredentials 是加密载荷，仅用于访问对象存储。
type KodoCredentials struct {
	AccessKey string
	SecretKey string
}

// seal 将 AK/SK 一同加密，密文不能挪用到其他工作区或连接。
func (r *KodoRepository) seal(workspaceID, id string, credentials KodoCredentials) ([]byte, error) {
	plain, err := json.Marshal(credentials)
	if err != nil {
		return nil, errors.New("无法编码存储凭证")
	}
	return r.cipher.Seal(nil, nil, plain, []byte(workspaceID+"/"+id)), nil
}

// open 为服务端签名或管理员编辑解密，不返回可能包含敏感数据的底层异常。
func (r *KodoRepository) open(row entity.KodoConnection) (KodoCredentials, error) {
	var result KodoCredentials
	plain, err := r.cipher.Open(nil, nil, row.Credentials, []byte(row.WorkspaceID+"/"+row.ID))
	if err != nil || json.Unmarshal(plain, &result) != nil {
		problem := domain.Problem("STORAGE_UNAVAILABLE", "credentials", "无法读取存储凭证，请联系管理员在「存储管理」中重新填写此连接的 AK 和 SK")
		return KodoCredentials{}, logging.Diagnose(problem, logging.Failure{
			Component:    "kodo",
			Operation:    "load_credentials",
			Reason:       "credentials_unreadable",
			ConnectionID: row.ID,
		})
	}
	return result, nil
}

// Save 创建授权；指定 ID 时在原工作台内更新路由及凭证。
func (r *KodoRepository) Save(ctx context.Context, grant kodo.Connection, create bool) error {
	row := entity.KodoConnection{
		ID: grant.ConnectionID, WorkspaceID: grant.WorkspaceID,
		Bucket: grant.Bucket, Prefix: grant.Prefix, ListOrigin: grant.ListOrigin,
		Purpose:    string(grant.Purpose),
		StatOrigin: grant.StatOrigin,
		S3Endpoint: grant.S3Endpoint, DownloadDomain: grant.DownloadDomain,
	}
	sealed, err := r.seal(row.WorkspaceID, row.ID, KodoCredentials{AccessKey: grant.AccessKey, SecretKey: grant.SecretKey})
	if err != nil {
		return err
	}
	row.Credentials = sealed
	if create {
		if err := r.database.Session(ctx).Create(&row).Error; err != nil {
			return databaseError("创建存储授权", err)
		}
		return nil
	}
	// 用途及位置固定，避免把结果写入配置转换为录制读取授权。
	result := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Where("workspace_id = ? AND id = ? AND bucket = ? AND prefix = ? AND purpose = ?",
			row.WorkspaceID, row.ID, row.Bucket, row.Prefix, row.Purpose).
		Select("list_origin", "stat_origin", "s3_endpoint", "download_domain", "credentials").Updates(&row)
	return checkKodoWrite(result)
}

// UpdateStatus 启停范围内的授权，停用无需读取凭证。
func (r *KodoRepository) UpdateStatus(ctx context.Context, workspaceID, id string, disabled bool) error {
	result := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Where("workspace_id = ? AND id = ?", workspaceID, id).Update("disabled", disabled)
	return checkKodoWrite(result)
}

// checkKodoWrite 区分写入故障与本工作台内未找到授权。
func checkKodoWrite(result *gorm.DB) error {
	if result.Error != nil {
		return databaseError("更新存储授权", result.Error)
	}
	if result.RowsAffected == 0 {
		return domain.Problem("NOT_FOUND", "connection_id", "未找到该工作台的存储连接")
	}
	return nil
}

// List 只查询管理界面所需的非凭证字段。
func (r *KodoRepository) List(ctx context.Context, workspaceID string) ([]entity.KodoConnection, error) {
	rows := []entity.KodoConnection{}
	err := r.database.Session(ctx).Select("id", "bucket", "prefix", "purpose", "disabled").
		Where("workspace_id = ?", workspaceID).Order("id").Find(&rows).Error
	if err != nil {
		return nil, databaseError("列出存储授权", err)
	}
	return rows, nil
}

// Settings 按范围读取编辑字段；停用或凭证无法解密的连接仍可编辑。
func (r *KodoRepository) Settings(ctx context.Context, workspaceID, id string) (kodo.ConnectionSettings, error) {
	var row entity.KodoConnection
	err := r.database.Session(ctx).Select("workspace_id", "id", "s3_endpoint", "download_domain", "credentials").
		Where("workspace_id = ? AND id = ?", workspaceID, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kodo.ConnectionSettings{}, domain.Problem("NOT_FOUND", "connection_id", "未找到该工作台的存储连接")
	}
	if err != nil {
		return kodo.ConnectionSettings{}, databaseError("读取存储连接配置", err)
	}
	settings := kodo.ConnectionSettings{
		S3Endpoint:     row.S3Endpoint,
		DownloadDomain: row.DownloadDomain,
	}
	credentials, err := r.open(row)
	if err != nil {
		// 保留地址和原授权，方便管理员原地更新已无法读取的凭证。
		logging.FromContext(ctx).With("workspace_id", workspaceID).
			LogAttrs(ctx, slog.LevelWarn, "kodo.settings_credentials_unreadable", logging.ErrorAttrs(err)...)
		settings.CredentialsNeedUpdate = true
		return settings, nil
	}
	settings.AccessKey = credentials.AccessKey
	settings.SecretKey = credentials.SecretKey
	return settings, nil
}

// ReadLocations 只返回工作台可见的启用目录，不读取任何密文或原点。
func (r *KodoRepository) ReadLocations(ctx context.Context, workspaceID string) ([]storage.Location, error) {
	locations := []storage.Location{}
	err := r.readableConnections(ctx, workspaceID).
		Select("id AS connection_id", "bucket", "prefix").
		Order("id").Find(&locations).Error
	if err != nil {
		return nil, databaseError("列出获准的存储目录", err)
	}
	return locations, nil
}

// ReadConnection 只解析当前调用方可读的共享录制来源。
func (r *KodoRepository) ReadConnection(ctx context.Context, workspaceID string, location storage.Location) (kodo.Connection, error) {
	var row entity.KodoConnection
	err := r.readableConnections(ctx, workspaceID).Where("id = ? AND bucket = ?", location.ConnectionID, location.Bucket).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kodo.Connection{}, storage.NoReadRoute()
	}
	if err != nil {
		return kodo.Connection{}, databaseError("查询存储授权", err)
	}
	if !strings.HasPrefix(location.Prefix, row.Prefix) {
		return kodo.Connection{}, storage.NoReadRoute()
	}
	credentials, err := r.open(row)
	if err != nil {
		return kodo.Connection{}, err
	}
	return kodo.Connection{
		WorkspaceID: workspaceID, Location: storage.Location{ConnectionID: row.ID, Bucket: row.Bucket, Prefix: row.Prefix},
		Purpose:    storage.Recording,
		ListOrigin: row.ListOrigin, StatOrigin: row.StatOrigin, S3Endpoint: row.S3Endpoint, DownloadDomain: row.DownloadDomain,
		AccessKey: credentials.AccessKey, SecretKey: credentials.SecretKey,
	}, nil
}

// lockRecordingRoot 只锁录制源授权行，不读取凭证或访问对象存储。
func lockRecordingRoot(query *gorm.DB, location storage.Location) error {
	var grant entity.KodoConnection
	err := query.Select("prefix").Clauses(clause.Locking{Strength: "SHARE"}).
		Where("id = ? AND bucket = ?", location.ConnectionID, location.Bucket).Take(&grant).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return databaseError("锁定存储读源授权", err)
	}
	if err != nil {
		return err
	}
	if !strings.HasPrefix(location.Prefix, grant.Prefix) {
		return storage.NoReadRoute()
	}
	return nil
}

// readableConnections 只返回当前调用方可读的启用录制来源。
func (r *KodoRepository) readableConnections(ctx context.Context, workspaceID string) *gorm.DB {
	return readableKodoConnections(ctx, r.database.Session(ctx), workspaceID)
}

// readableKodoConnections 供读源和登记写入事务共用相同的授权条件。
func readableKodoConnections(ctx context.Context, db *gorm.DB, workspaceID string) *gorm.DB {
	db = db.Model(&entity.KodoConnection{}).
		Where("workspace_id = ? AND purpose = ? AND disabled = ?", workspaceID, storage.Recording, false)
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.Kind != auth.ConsoleSession || identity.WorkspaceID != workspaceID || workspaceID != domain.WorkspaceID {
		return db.Where("FALSE")
	}
	return db
}
