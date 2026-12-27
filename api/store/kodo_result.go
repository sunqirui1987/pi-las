// 本文件只投影可用于保存目标的授权，不解析或解密存储凭证。
package store

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ResultLocations 查找当前共享工作台中已开放写入的正式结果区。
func (r *KodoRepository) ResultLocations(ctx context.Context, workspaceID string) ([]kodo.Location, error) {
	locations := []kodo.Location{}
	if err := r.resultConnections(ctx, workspaceID).Order("id").Find(&locations).Error; err != nil {
		return nil, databaseError("列出正式结果区", err)
	}
	return locations, nil
}

// ResultLocation 按范围查询结果区；登记时持有共享锁直到数据集与回执提交。
func (r *KodoRepository) ResultLocation(ctx context.Context, workspaceID, id string, lock bool) (kodo.Location, error) {
	var location kodo.Location
	query := r.resultConnections(ctx, workspaceID).Where("id = ?", id)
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
func (r *KodoRepository) resultConnections(ctx context.Context, workspaceID string) *gorm.DB {
	query := r.database.Session(ctx).Model(&entity.KodoConnection{}).
		Select("id AS connection_id", "bucket", "prefix").
		Where("workspace_id = ? AND disabled = ? AND result_only = ? AND upload_origin <> ''", workspaceID, false, true)
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.WorkspaceID != workspaceID || workspaceID != domain.WorkspaceID || identity.Kind != auth.ConsoleSession || identity.Subject == "" {
		return query.Where("FALSE")
	}
	return query
}
