// 本文件为代码算子固定调用所需的共享连接修订，并记录独立测试通过状态。
package store

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OperatorVerificationRepository 为代码目录提供执行绑定和独立验证状态。
type OperatorVerificationRepository struct {
	connections *ModelConnectionRepository
}

// NewOperatorVerificationRepository 注入连接仓储，不返回凭证给运行协调器。
func NewOperatorVerificationRepository(connections *ModelConnectionRepository) *OperatorVerificationRepository {
	return &OperatorVerificationRepository{connections: connections}
}

// Binding 只解析服务端依赖，未配置或凭证失效时不返回可用修订。
func (r *OperatorVerificationRepository) Binding(ctx context.Context, workspace string, dependency operator.Dependency) (operatortask.ExecutionBinding, error) {
	if workspace != domain.WorkspaceID {
		return operatortask.ExecutionBinding{}, notFound("operator_id")
	}
	var state operatortask.ExecutionBinding
	if dependency.RequiresModelConnection {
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

// State 返回同一次连接读取的修订、示例模型与该算子的执行资格。
func (r *OperatorVerificationRepository) State(ctx context.Context, workspace, id string, dependency operator.Dependency) (operatortask.VerificationState, error) {
	binding, err := r.Binding(ctx, workspace, dependency)
	if err != nil || dependency.RequiresModelConnection && binding.Revision == "" {
		return operatortask.VerificationState{}, err
	}
	state := operatortask.VerificationState{ExecutionBinding: binding}
	var verification entity.OperatorVerification
	err = r.connections.database.Session(ctx).
		Where("workspace_id = ? AND operator_id = ? AND connection_revision = ? AND config_revision = ?", workspace, id, state.Revision, dependency.ConfigRevision).
		Take(&verification).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return state, nil
	}
	if err != nil {
		return operatortask.VerificationState{}, databaseError("读取算子验证状态", err)
	}
	state.Available = true
	return state, nil
}

// CompleteTest 在完成事务中记录算子验证结果；模型算子先锁定当次已验证的连接修订。
func (r *OperatorVerificationRepository) CompleteTest(ctx context.Context, workspace, id, revision, configRevision string) error {
	if workspace != domain.WorkspaceID {
		return notFound("operator_id")
	}
	database := r.connections.database
	if !database.InTransaction(ctx) {
		return domain.Problem("INTERNAL_ERROR", "operator_id", "算子验证必须与测试结果一起保存")
	}
	if revision != "" {
		if err := lockModelRevision(database.Session(ctx), workspace, revision); err != nil {
			return err
		}
	}
	verification := entity.OperatorVerification{
		WorkspaceID: workspace, OperatorID: id, ConnectionRevision: revision, ConfigRevision: configRevision,
	}
	err := database.Session(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "operator_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"connection_revision", "config_revision"}),
	}).Create(&verification).Error
	if err != nil {
		return databaseError("记录代码算子验证结果", err)
	}
	return nil
}

// lockModelRevision 锁定仍匹配的连接；调用方持事务直至验证或派发标记提交。
func lockModelRevision(db *gorm.DB, workspace, revision string) error {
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
