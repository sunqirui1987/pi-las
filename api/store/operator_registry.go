// 本文件只维护算子 ID 在共享工作台的登记。
package store

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OperatorRegistry 由迁移写入，由网关只读查询。
type OperatorRegistry struct {
	database *Database
}

// NewOperatorRegistry 复用已有数据库和迁移事务。
func NewOperatorRegistry(database *Database) *OperatorRegistry {
	return &OperatorRegistry{database: database}
}

// Register 幂等登记一个 ID；仅新增时返回 true。
func (r *OperatorRegistry) Register(ctx context.Context, workspace, id string) (bool, error) {
	row := entity.OperatorRegistration{WorkspaceID: workspace, OperatorID: id}
	result := r.database.Session(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if result.Error != nil {
		return false, databaseError("登记算子", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// List 返回指定工作空间登记的全部 ID。
func (r *OperatorRegistry) List(ctx context.Context, workspace string) ([]string, error) {
	ids := []string{}
	err := r.database.Session(ctx).Model(&entity.OperatorRegistration{}).Where("workspace_id = ?", workspace).Pluck("operator_id", &ids).Error
	if err != nil {
		return nil, databaseError("读取算子目录", err)
	}
	return ids, nil
}

// Exists 检查指定工作空间的一个 ID，区分未登记与读取失败。
func (r *OperatorRegistry) Exists(ctx context.Context, workspace, id string) (bool, error) {
	var row entity.OperatorRegistration
	err := r.database.Session(ctx).Where("workspace_id = ? AND operator_id = ?", workspace, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, databaseError("读取算子登记", err)
	}
	return true, nil
}
