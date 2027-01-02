// 本文件只向成员和已授权的采集提供启用的结果根，读源不具备写权限。
package store

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// resultGrants 按工作台、用途和成员身份限制可用于导出的连接。
func (r *KodoRepository) resultGrants(ctx context.Context, workspace string) *gorm.DB {
	query := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Where("workspace_id = ? AND purpose = ? AND disabled = ?", workspace, storage.Result, false)
	if device, err := auth.RequireDevice(ctx); err == nil && device.WorkspaceID == workspace {
		db := r.database.Session(ctx)
		enabled := db.Model(&entity.User{}).Select("id").Where("disabled = ?", false)
		active := db.Model(&entity.Capture{}).Select("id").
			Where("workspace_id = ? AND id = ? AND owner IN (?)", workspace, device.Subject, enabled).
			Where("state IN ? AND expires_at > ?", []string{"RECEIVING", "STOPPING"}, time.Now())
		if device.DeviceKeyID != "" {
			active = active.Where("plan IS NULL AND api_key_id = ?", device.DeviceKeyID)
		} else {
			active = active.Where("plan IS NOT NULL")
		}
		return query.Where("EXISTS (?)", active)
	}
	actor, err := auth.RequireMember(ctx)
	if err != nil || actor.WorkspaceID != workspace {
		return query.Where("FALSE")
	}
	return query
}

// ResultLocations 只投影管理员已授权的结果目录，不向成员暴露配置和签名材料。
func (r *KodoRepository) ResultLocations(ctx context.Context, workspace string) ([]storage.Location, error) {
	var rows []entity.KodoConnection
	err := r.resultGrants(ctx, workspace).Select("id", "bucket", "prefix").Order("id").Find(&rows).Error
	if err != nil {
		return nil, databaseError("查询结果存储", err)
	}
	locations := make([]storage.Location, 0, len(rows))
	for _, row := range rows {
		locations = append(locations, storage.Location{ConnectionID: row.ID, Bucket: row.Bucket, Prefix: row.Prefix})
	}
	return locations, nil
}

// ResultConnection 每个对象重新核对完整授权根，拒绝切换目录或通过源连接上传。
func (r *KodoRepository) ResultConnection(ctx context.Context, workspace string, root storage.Location) (kodo.Connection, error) {
	var row entity.KodoConnection
	query := r.resultGrants(ctx, workspace)
	// 仅在登记事务内锁定精确授权行，云端对象读写绝不持锁。
	if r.database.InTransaction(ctx) {
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	err := query.Where("id = ? AND bucket = ? AND prefix = ?", root.ConnectionID, root.Bucket, root.Prefix).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kodo.Connection{}, domain.Problem("NO_ALLOWED_ROUTE", "connection_id", "没有可用的结果存储")
	}
	if err != nil {
		return kodo.Connection{}, databaseError("核对结果目录", err)
	}
	keys, err := r.open(row)
	if err != nil {
		return kodo.Connection{}, err
	}
	grant := kodo.Connection{
		WorkspaceID: workspace,
		Location:    root,
		Purpose:     storage.Result,
		S3Endpoint:  row.S3Endpoint,
		AccessKey:   keys.AccessKey,
		SecretKey:   keys.SecretKey,
	}
	if device, err := auth.RequireDevice(ctx); err == nil {
		grant.AllowedPrefix = storage.CapturePrefix(device.Subject)
	}
	return grant, nil
}
