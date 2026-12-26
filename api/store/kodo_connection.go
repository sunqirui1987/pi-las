package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// KodoRepository 保存与解析项目授权，凭证密文绑定项目及授权 ID。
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
func (r *KodoRepository) seal(project, id string, credentials KodoCredentials) ([]byte, error) {
	plain, err := json.Marshal(credentials)
	if err != nil {
		return nil, errors.New("无法编码存储凭证")
	}
	return r.cipher.Seal(nil, nil, plain, []byte(project+"/"+id)), nil
}

// open 仅在签名时解密，不返回可能包含敏感数据的底层异常。
func (r *KodoRepository) open(row entity.KodoConnection) (KodoCredentials, error) {
	var result KodoCredentials
	plain, err := r.cipher.Open(nil, nil, row.Credentials, []byte(row.ProjectID+"/"+row.ID))
	if err != nil || json.Unmarshal(plain, &result) != nil {
		return KodoCredentials{}, errors.New("无法解密存储凭证")
	}
	return result, nil
}

// Save 创建授权；指定 ID 时在原项目内更新路由及凭证。
func (r *KodoRepository) Save(ctx context.Context, grant kodo.Connection, create bool) error {
	row := entity.KodoConnection{
		ID: grant.ConnectionID, ProjectID: grant.Project,
		Bucket: grant.Bucket, Prefix: grant.Prefix, ListOrigin: grant.ListOrigin, ResultOnly: grant.ResultOnly,
		StatOrigin: grant.StatOrigin, UploadOrigin: grant.UploadOrigin, DownloadOrigin: grant.DownloadOrigin,
	}
	sealed, err := r.seal(row.ProjectID, row.ID, KodoCredentials{AccessKey: grant.AccessKey, SecretKey: grant.SecretKey})
	if err != nil {
		return err
	}
	row.Credentials = sealed
	return r.database.Session(ctx).Transaction(func(tx *gorm.DB) error {
		if create {
			if err := checkKodoBoundaries(tx, row); err != nil {
				return err
			}
			if err := tx.Create(&row).Error; err != nil {
				return databaseError("创建存储授权", err)
			}
			return nil
		}
		// 已配置连接的用途、Bucket 和前缀不可变；历史运行不会被换到别处。
		result := tx.Model(&entity.KodoConnection{}).
			Where("project_id = ? AND id = ? AND bucket = ? AND prefix = ? AND result_only = ?", row.ProjectID, row.ID, row.Bucket, row.Prefix, row.ResultOnly).
			Select("list_origin", "stat_origin", "download_origin", "upload_origin", "credentials").Updates(&row)
		return checkKodoWrite(result)
	})
}

// checkKodoBoundaries 串行化同一工作区与 Bucket 内的连接新增，包括没有任何行可加锁的首个连接。
func checkKodoBoundaries(tx *gorm.DB, row entity.KodoConnection) error {
	// GORM 行锁不能锁定尚未存在的配置。事务级锁只覆盖当前范围和 Bucket 的检验及插入。
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "pilas:kodo:"+row.ProjectID+"/"+row.Bucket).Error; err != nil {
		return databaseError("锁定存储目录边界", err)
	}
	var prefixes []string
	err := tx.Model(&entity.KodoConnection{}).
		Where("project_id = ? AND bucket = ? AND result_only <> ?", row.ProjectID, row.Bucket, row.ResultOnly).
		Pluck("prefix", &prefixes).Error
	if err != nil {
		return databaseError("校验存储目录边界", err)
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(row.Prefix, prefix) || strings.HasPrefix(prefix, row.Prefix) {
			return domain.Problem("CONFLICT", "prefix", "同一空间的源目录与正式结果区不能重叠")
		}
	}
	return nil
}

// UpdateStatus 启停范围内的授权，停用无需读取凭证。
func (r *KodoRepository) UpdateStatus(ctx context.Context, project, id string, disabled bool) error {
	result := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Where("project_id = ? AND id = ?", project, id).Update("disabled", disabled)
	return checkKodoWrite(result)
}

// checkKodoWrite 区分写入故障与本项目内未找到授权。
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
func (r *KodoRepository) List(ctx context.Context, project string) ([]entity.KodoConnection, error) {
	rows := []entity.KodoConnection{}
	err := r.database.Session(ctx).Select("id", "bucket", "prefix", "download_origin", "disabled", "automation_read", "result_only").
		Where("project_id = ?", project).Order("id").Find(&rows).Error
	if err != nil {
		return nil, databaseError("列出存储授权", err)
	}
	return rows, nil
}

// ReadLocations 只返回工作台可见的启用目录，不读取任何密文或原点。
func (r *KodoRepository) ReadLocations(ctx context.Context, project string) ([]kodo.Location, error) {
	locations := []kodo.Location{}
	err := r.readableConnections(ctx, project).
		Select("id AS connection_id", "bucket", "prefix").
		Order("id").Find(&locations).Error
	if err != nil {
		return nil, databaseError("列出获准的存储目录", err)
	}
	return locations, nil
}

// ReadConnection 供控制台读取共享源或精确的已发布结果，目录校验后才解密凭证。
func (r *KodoRepository) ReadConnection(ctx context.Context, project string, location kodo.Location) (kodo.Connection, error) {
	identity, ok := runStoreIdentity(ctx, project)
	if !ok || identity.Kind != auth.ConsoleSession {
		return r.sourceConnection(ctx, project, location)
	}
	return r.RunSourceConnection(ctx, project, location)
}

// sourceConnection 只解析源存储授权；客户 Key 还必须有该源的自动化读授权。
func (r *KodoRepository) sourceConnection(ctx context.Context, project string, location kodo.Location) (kodo.Connection, error) {
	var row entity.KodoConnection
	err := r.readableConnections(ctx, project).Where("id = ? AND bucket = ?", location.ConnectionID, location.Bucket).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kodo.Connection{}, kodo.NoReadRoute()
	}
	if err != nil {
		return kodo.Connection{}, databaseError("查询存储授权", err)
	}
	if !strings.HasPrefix(location.Prefix, row.Prefix) {
		return kodo.Connection{}, kodo.NoReadRoute()
	}
	credentials, err := r.open(row)
	if err != nil {
		return kodo.Connection{}, err
	}
	return kodo.Connection{
		Project: project, Location: kodo.Location{ConnectionID: row.ID, Bucket: row.Bucket, Prefix: row.Prefix},
		ListOrigin: row.ListOrigin, StatOrigin: row.StatOrigin, UploadOrigin: row.UploadOrigin, AutomationRead: row.AutomationRead, DownloadOrigin: row.DownloadOrigin,
		AccessKey: credentials.AccessKey, SecretKey: credentials.SecretKey,
	}, nil
}

// lockSnapshotLocation 只按原快照位置锁定发布所需的当前读授权。
func (r *KodoRepository) lockSnapshotLocation(ctx context.Context, project, snapshotID, datasetID string) error {
	var snapshot entity.Snapshot
	query := r.database.Session(ctx).Select("dataset_id", "connection_id", "bucket", "prefix").
		Where("project = ? AND id = ?", project, snapshotID)
	if datasetID != "" {
		query = query.Where("dataset_id = ?", datasetID)
	}
	err := query.Take(&snapshot).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kodo.NoReadRoute()
	}
	if err != nil {
		return databaseError("读取待发布结果的源快照", err)
	}
	location := snapshotLocation(snapshot)
	if !location.Valid() {
		return kodo.NoReadRoute()
	}
	err = lockRecordingRoot(r.readableConnections(ctx, project), location)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		_, err := r.publishedReadGrant(ctx, project, location, true)
		return err
	}
	return err
}

// lockRecordingRoot 只锁录制源授权行，不读取凭证或访问对象存储。
func lockRecordingRoot(query *gorm.DB, location kodo.Location) error {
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
		return kodo.NoReadRoute()
	}
	return nil
}

// readableConnections 只允许访问共享目录；自动化调用需要额外的读取授权。
func (r *KodoRepository) readableConnections(ctx context.Context, project string) *gorm.DB {
	return readableKodoConnections(ctx, r.database.Session(ctx), project)
}

// readableKodoConnections 供读源和登记写入事务共用相同的授权条件。
func readableKodoConnections(ctx context.Context, db *gorm.DB, project string) *gorm.DB {
	db = db.Model(&entity.KodoConnection{}).Where("project_id = ? AND disabled = ? AND result_only = ?", project, false, false)
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.ProjectID != project || project != domain.WorkspaceID {
		return db.Where("FALSE")
	}
	switch identity.Kind {
	case auth.ProjectToken:
		return db.Where("automation_read = ?", true)
	case auth.ConsoleSession:
		if identity.Subject != "" {
			return db
		}
		return db.Where("FALSE")
	default:
		return db.Where("FALSE")
	}
}

// SetAutomationRead 设置服务令牌的独立读取授权，不影响浏览器读取源目录。
func (r *KodoRepository) SetAutomationRead(ctx context.Context, ownerID, connectionID string, allowed bool) error {
	result := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Where("project_id = ? AND id = ? AND result_only = ?", ownerID, connectionID, false).Update("automation_read", allowed)
	return checkKodoWrite(result)
}
