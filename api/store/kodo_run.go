// 本文件只解析正式执行固定的源目录、目标根和已发布结果授权。
package store

import (
	"context"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RunSourceConnection 允许普通获准源，或数据库已发布结果的精确目录。
func (r *KodoRepository) RunSourceConnection(ctx context.Context, workspaceID string, location kodo.Location) (kodo.Connection, error) {
	_, ok := runStoreIdentity(ctx, workspaceID)
	if !ok {
		return kodo.Connection{}, kodo.NoReadRoute()
	}
	connection, err := r.sourceConnection(ctx, workspaceID, location)
	if err == nil {
		return connection, nil
	}
	var routeProblem *domain.Error
	if !errors.As(err, &routeProblem) || routeProblem.Code != "NO_ALLOWED_ROUTE" {
		return kodo.Connection{}, err
	}
	row, err := r.publishedReadGrant(ctx, workspaceID, location, false)
	if err != nil {
		return kodo.Connection{}, err
	}
	credentials, err := r.open(row)
	if err != nil {
		return kodo.Connection{}, err
	}
	return runConnection(row, credentials, location), nil
}

// publishedReadGrant 验证结果登记以及原结果区授权，发布时锁定连接至提交。
func (r *KodoRepository) publishedReadGrant(ctx context.Context, workspaceID string, location kodo.Location, lock bool) (entity.KodoConnection, error) {
	if _, ok := runStoreIdentity(ctx, workspaceID); !ok {
		return entity.KodoConnection{}, kodo.NoReadRoute()
	}
	var row entity.KodoConnection
	query := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Where("workspace_id = ? AND id = ? AND bucket = ? AND disabled = ? AND result_only = ?", workspaceID, location.ConnectionID, location.Bucket, false, true)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	if err := query.Take(&row).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return entity.KodoConnection{}, kodo.NoReadRoute()
	} else if err != nil {
		return entity.KodoConnection{}, databaseError("查询运行结果区", err)
	}
	var count int64
	err := r.database.Session(ctx).Model(&entity.Dataset{}).
		Where("workspace_id = ? AND source = ? AND connection_id = ? AND bucket = ? AND prefix = ? AND published_snapshot_id <> ''", workspaceID, "KODO", location.ConnectionID, location.Bucket, location.Prefix).
		Count(&count).Error
	if err != nil {
		return entity.KodoConnection{}, databaseError("核对已发布运行结果", err)
	}
	if count != 1 || !strings.HasPrefix(location.Prefix, row.Prefix) {
		return entity.KodoConnection{}, kodo.NoReadRoute()
	}
	var targets []entity.Dataset
	err = r.database.Session(ctx).Model(&entity.Dataset{}).
		Where("workspace_id = ? AND source = ? AND connection_id = ? AND bucket = ?", workspaceID, "TARGET", location.ConnectionID, location.Bucket).
		Find(&targets).Error
	if err != nil {
		return entity.KodoConnection{}, databaseError("核对运行结果目标", err)
	}
	published := false
	for _, target := range targets {
		if strings.HasPrefix(location.Prefix, target.Prefix+kodo.RunDirectory) {
			published = true
			break
		}
	}
	if !published {
		return entity.KodoConnection{}, kodo.NoReadRoute()
	}
	return row, nil
}

// RunTargetConnection 只解析与 TARGET 记录精确匹配的结果根。
func (r *KodoRepository) RunTargetConnection(ctx context.Context, workspaceID string, location kodo.Location) (kodo.Connection, error) {
	if _, ok := runStoreIdentity(ctx, workspaceID); !ok {
		return kodo.Connection{}, kodo.NoReadRoute()
	}
	var row entity.KodoConnection
	err := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Where("workspace_id = ? AND id = ? AND bucket = ? AND disabled = ? AND result_only = ?", workspaceID, location.ConnectionID, location.Bucket, false, true).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kodo.Connection{}, kodo.NoReadRoute()
	}
	if err != nil {
		return kodo.Connection{}, databaseError("查询运行结果区", err)
	}
	var count int64
	err = r.database.Session(ctx).Model(&entity.Dataset{}).
		Where("workspace_id = ? AND source = ? AND connection_id = ? AND bucket = ? AND prefix = ?", workspaceID, "TARGET", location.ConnectionID, location.Bucket, location.Prefix).
		Count(&count).Error
	if err != nil {
		return kodo.Connection{}, databaseError("核对已登记的运行结果目标", err)
	}
	if count != 1 || !strings.HasPrefix(location.Prefix, row.Prefix) {
		return kodo.Connection{}, kodo.NoReadRoute()
	}
	credentials, err := r.open(row)
	if err != nil {
		return kodo.Connection{}, err
	}
	return runConnection(row, credentials, location), nil
}

// runStoreIdentity 拒绝工作区之外或没有具名操作人的存储请求。
func runStoreIdentity(ctx context.Context, workspaceID string) (auth.Identity, bool) {
	identity, ok := auth.FromContext(ctx)
	allowed := identity.Kind == auth.ConsoleSession || identity.Kind == auth.ClientToken
	return identity, ok && allowed && workspaceID == domain.WorkspaceID && identity.WorkspaceID == workspaceID && identity.Subject != ""
}

// runConnection 将结果区连接缩小到本次获准的精确目录。
func runConnection(row entity.KodoConnection, credentials KodoCredentials, location kodo.Location) kodo.Connection {
	return kodo.Connection{
		WorkspaceID: row.WorkspaceID, Location: location, ListOrigin: row.ListOrigin, StatOrigin: row.StatOrigin,
		UploadOrigin: row.UploadOrigin,
		S3Endpoint:   row.S3Endpoint, DownloadDomain: row.DownloadDomain, ResultOnly: true,
		AccessKey: credentials.AccessKey, SecretKey: credentials.SecretKey,
	}
}
