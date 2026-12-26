// 本文件只投影可用于保存目标的授权，不解析或解密存储凭证。
package store

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ResultLocations 查找当前共享工作台中已开放写入的正式结果区。
func (r *KodoRepository) ResultLocations(ctx context.Context, project string) ([]kodo.Location, error) {
	locations := []kodo.Location{}
	if err := r.resultConnections(ctx, project).Order("id").Find(&locations).Error; err != nil {
		return nil, databaseError("列出正式结果区", err)
	}
	return locations, nil
}

// ResultLocation 按范围查询结果区；登记时持有共享锁直到数据集与回执提交。
func (r *KodoRepository) ResultLocation(ctx context.Context, project, id string, lock bool) (kodo.Location, error) {
	var location kodo.Location
	query := r.resultConnections(ctx, project).Where("id = ?", id)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	err := query.Take(&location).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kodo.Location{}, domain.Problem("NO_ALLOWED_ROUTE", "connection_id", "此正式结果区未启用或未授权，请重新选择")
	}
	if err != nil {
		return kodo.Location{}, databaseError("查询正式结果区", err)
	}
	return location, nil
}

// resultConnections 不允许源目录或服务令牌获得预留结果目录的权限。
func (r *KodoRepository) resultConnections(ctx context.Context, project string) *gorm.DB {
	query := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Select("id AS connection_id", "bucket", "prefix").
		Where("project_id = ? AND disabled = ? AND result_only = ? AND upload_origin <> ''", project, false, true)
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.ProjectID != project || project != domain.WorkspaceID || identity.Kind != auth.ConsoleSession || identity.Subject == "" {
		return query.Where("FALSE")
	}
	return query
}

// TestConnection 只在具名管理员的测试服务内解析结果区凭证，普通读源和正式目标不能用它。
func (r *KodoRepository) TestConnection(ctx context.Context, project string, location kodo.Location) (kodo.Connection, error) {
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.Role != account.PlatformAdmin {
		return kodo.Connection{}, kodo.NoReadRoute()
	}
	var row entity.KodoConnection
	err := r.resultConnections(ctx, project).Select("*").Where("id = ? AND bucket = ?", location.ConnectionID, location.Bucket).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kodo.Connection{}, kodo.NoReadRoute()
	}
	if err != nil {
		return kodo.Connection{}, databaseError("查询算子测试结果区", err)
	}
	root := kodo.Location{ConnectionID: row.ID, Bucket: row.Bucket, Prefix: row.Prefix}
	if !kodo.IsTestLocation(root, location) {
		return kodo.Connection{}, kodo.NoReadRoute()
	}
	credentials, err := r.open(row)
	if err != nil {
		return kodo.Connection{}, err
	}
	return kodo.Connection{
		Project: project, Location: location, ResultOnly: true,
		ListOrigin: row.ListOrigin, StatOrigin: row.StatOrigin, UploadOrigin: row.UploadOrigin, DownloadOrigin: row.DownloadOrigin,
		AccessKey: credentials.AccessKey, SecretKey: credentials.SecretKey,
	}, nil
}
