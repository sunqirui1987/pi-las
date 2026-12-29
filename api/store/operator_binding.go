// 本文件为代码算子固定调用所需的共享连接修订，不向调用方暴露密钥。
package store

import (
	"context"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OperatorBindingRepository 为代码目录解析运行所需的实际连接。
type OperatorBindingRepository struct {
	connections *ModelConnectionRepository
	lake        *LASConnectionRepository
}

// NewOperatorBindingRepository 注入连接仓储，不返回凭证给运行协调器。
func NewOperatorBindingRepository(connections *ModelConnectionRepository, lake *LASConnectionRepository) *OperatorBindingRepository {
	return &OperatorBindingRepository{connections: connections, lake: lake}
}

// Binding 只解析服务端依赖，未配置或凭证失效时不返回可用修订。
func (r *OperatorBindingRepository) Binding(ctx context.Context, workspace string, dependency operator.Dependency) (operatortask.ExecutionBinding, error) {
	if workspace != domain.WorkspaceID {
		return operatortask.ExecutionBinding{}, notFound("operator_id")
	}
	var state operatortask.ExecutionBinding
	switch dependency.Connection {
	case operator.LASConnection, operator.LASArkConnection:
		row, keys, err := r.lake.read(ctx, workspace, false)
		if err != nil || keys.APIKey == "" {
			return state, err
		}
		state.Revision = row.Revision
		if dependency.Connection == operator.LASArkConnection {
			state.Revision = row.ArkRevision
		}
	case operator.ModelConnection:
		connection, err := r.connections.read(ctx, workspace)
		if err != nil {
			return operatortask.ExecutionBinding{}, err
		}
		if _, err := r.connections.decrypt(connection); err != nil {
			return operatortask.ExecutionBinding{}, nil
		}
		state.Revision = connection.Revision
		state.DefaultModel = connection.DefaultModel
	}
	return state, nil
}

// lockConnectionRevision 锁定仍匹配的连接；调用方持事务直至派发标记提交。
func lockConnectionRevision(db *gorm.DB, workspace, revision string) error {
	// 修订由仓储签发，前缀区分需要锁定的连接表。
	if strings.HasPrefix(revision, lasRevisionPrefix) {
		var row entity.LASConnection
		err := db.Clauses(clause.Locking{Strength: "SHARE"}).
			Where("workspace_id = ? AND (revision = ? OR ark_revision = ?)", workspace, revision, revision).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return las.Changed()
		}
		return databaseError("复核火山数据湖连接修订", err)
	}
	var connection entity.ModelConnection
	err := db.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("workspace_id = ? AND revision = ?", workspace, revision).Take(&connection).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return modelconnection.Changed()
	}
	if err != nil {
		return databaseError("复核固定的模型连接修订", err)
	}
	return nil
}
