// 本文件在远端调用前保存预约和派发标记，事务不访问网络。
package store

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"gorm.io/gorm"
)

const (
	phaseAgent            = "AGENT_DISPATCHED"
	phaseEnvironmentReady = "ENVIRONMENT_READY"
	phaseEnvironment      = "ENVIRONMENT_DISPATCHED"
	managedVersion        = "1"
)

// lockOperatorVersion 串行化普通登记与远端预约，版本不存在时也能加锁。
func (r *OperatorDirectory) lockOperatorVersion(ctx context.Context, project, id, version string) error {
	return r.lockRegistration(ctx, "pilas:register:"+project+"/"+id+"/"+version)
}

// lockRegistration 使用 PostgreSQL 事务级锁，不锁住其他登记请求。
func (r *OperatorDirectory) lockRegistration(ctx context.Context, name string) error {
	if err := r.database.Session(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", name).Error; err != nil {
		return databaseError("锁定算子登记", err)
	}
	return nil
}

// ReserveAgentVersion 为新请求分配标识，或读取已有的可恢复检查点。
func (r *OperatorDirectory) ReserveAgentVersion(ctx context.Context, request operator.AgentRegistration) (operator.AgentReservation, error) {
	var result operator.AgentReservation
	err := r.database.Transaction(ctx, func(ctx context.Context) error {
		if err := r.lockRegistration(ctx, "pilas:agent:"+request.Project+"/"+request.Author+"/"+request.Key); err != nil {
			return err
		}
		var row entity.AgentRegistration
		db := r.database.Session(ctx)
		err := agentReplay(db, request).Take(&row).Error
		if err == nil {
			result, err = r.replayAgent(ctx, request, row)
			return err
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return databaseError("读取智能体登记回执", err)
		}
		id := domain.ID("managed_")
		if err := r.lockOperatorVersion(ctx, request.Project, id, managedVersion); err != nil {
			return err
		}
		var occupied int64
		err = db.Model(&entity.OperatorVersion{}).Where("project = ? AND operator_id = ? AND version = ?", request.Project, id, managedVersion).Count(&occupied).Error
		if err != nil {
			return databaseError("检查算子标识", err)
		}
		if occupied != 0 {
			return domain.Problem("CONFLICT", "operator_id", "算子标识已占用，请重试")
		}
		row = entity.AgentRegistration{
			Project: request.Project, OperatorID: id, Version: managedVersion,
			Author: request.Author, Key: request.Key, Digest: request.Digest, Phase: phaseAgent,
		}
		if err := db.Create(&row).Error; err != nil {
			return databaseError("预约智能体登记版本", err)
		}
		result.OperatorID = id
		return nil
	})
	return result, err
}

// replayAgent 只继续明确未派发的环境阶段，不重试未决副作用。
func (r *OperatorDirectory) replayAgent(ctx context.Context, request operator.AgentRegistration, row entity.AgentRegistration) (operator.AgentReservation, error) {
	if row.Digest != request.Digest {
		return operator.AgentReservation{}, domain.Problem("CONFLICT", "Idempotency-Key", "同一幂等键不能登记不同算子配置")
	}
	if row.Completed {
		version, err := r.LookupVersion(ctx, request.Project, row.OperatorID, row.Version)
		return operator.AgentReservation{Completed: &version}, err
	}
	if row.Phase != phaseEnvironmentReady {
		return operator.AgentReservation{}, operator.AgentCreationUnknown()
	}
	receipt := &operator.AgentReceipt{ID: row.AgentID, BaseURL: row.BaseURL, ModelID: row.ModelID, Version: row.AgentVersion}
	return operator.AgentReservation{OperatorID: row.OperatorID, Agent: receipt}, nil
}

// SaveAgentReceipt 先持久化 Agent，再允许领取环境阶段。
func (r *OperatorDirectory) SaveAgentReceipt(ctx context.Context, request operator.AgentRegistration, receipt operator.AgentReceipt) error {
	updates := map[string]any{
		"agent_id": receipt.ID, "agent_version": receipt.Version, "base_url": receipt.BaseURL,
		"model_id": receipt.ModelID, "phase": phaseEnvironmentReady,
	}
	return checkAgentRegistration(pendingAgent(r.database.Session(ctx), request, phaseAgent).Updates(updates))
}

// DispatchEnvironment 用原子条件更新保证仅一个请求能派发环境。
func (r *OperatorDirectory) DispatchEnvironment(ctx context.Context, request operator.AgentRegistration) error {
	return checkAgentRegistration(pendingAgent(r.database.Session(ctx), request, phaseEnvironmentReady).Update("phase", phaseEnvironment))
}

// AllowEnvironmentRetry 保留 Agent 回执，仅在明确拒绝后释放环境派发标记。
func (r *OperatorDirectory) AllowEnvironmentRetry(ctx context.Context, request operator.AgentRegistration) error {
	return checkAgentRegistration(pendingAgent(r.database.Session(ctx), request, phaseEnvironment).Update("phase", phaseEnvironmentReady))
}

// FinishAgentVersion 原子结算回执和不可变公开、私有版本。
func (r *OperatorDirectory) FinishAgentVersion(ctx context.Context, request operator.AgentRegistration, version operator.Version, config operator.InvocationConfig) error {
	return r.database.Transaction(ctx, func(ctx context.Context) error {
		record := pendingAgent(r.database.Session(ctx), request, phaseEnvironment).
			Where("operator_id = ? AND version = ?", version.ID, version.Version).Update("completed", true)
		if err := checkAgentRegistration(record); err != nil {
			return err
		}
		return r.insertVersion(ctx, request.Project, request.Author, version, config)
	})
}

// ReleaseAgentVersion 仅撤回没有远端 Agent 副作用的预约。
func (r *OperatorDirectory) ReleaseAgentVersion(ctx context.Context, request operator.AgentRegistration) error {
	return checkAgentRegistration(pendingAgent(r.database.Session(ctx), request, phaseAgent).Delete(&entity.AgentRegistration{}))
}

// agentReplay 固定重放身份，不借用其他工作空间或操作人的预约。
func agentReplay(db *gorm.DB, request operator.AgentRegistration) *gorm.DB {
	return db.Where("project = ? AND author = ? AND replay_key = ?", request.Project, request.Author, request.Key)
}

// pendingAgent 精确匹配尚未结算的预约和预期阶段。
func pendingAgent(db *gorm.DB, request operator.AgentRegistration, phase string) *gorm.DB {
	return agentReplay(db.Model(&entity.AgentRegistration{}), request).
		Where("digest = ? AND completed = ? AND phase = ?", request.Digest, false, phase)
}

// checkAgentRegistration 确认只变更本次尚未结算的预约。
func checkAgentRegistration(result *gorm.DB) error {
	if result.Error != nil {
		return databaseError("结算智能体登记预约", result.Error)
	}
	if result.RowsAffected != 1 {
		return operator.AgentCreationUnknown()
	}
	return nil
}
