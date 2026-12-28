// 本文件保存运行、步骤与同一时刻可见的控制台状态。
package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"gorm.io/gorm"
)

// WorkflowRunRepository 使用回执、录制登记和算子共用的 GORM 事务边界。
type WorkflowRunRepository struct {
	database *Database
}

// NewWorkflowRunRepository 装配已初始化的数据库。
func NewWorkflowRunRepository(database *Database) *WorkflowRunRepository {
	return &WorkflowRunRepository{database: database}
}

// Create 仅在受理事务中插入运行和步骤，幂等回执失败时全部回滚。
func (r *WorkflowRunRepository) Create(ctx context.Context, row entity.WorkflowRun, steps []entity.WorkflowRunStep) error {
	if !r.database.InTransaction(ctx) {
		return errors.New("工作流受理需要幂等事务")
	}
	session := r.database.Session(ctx)
	if err := session.Create(&row).Error; err != nil {
		return databaseError("登记工作流运行", err)
	}
	return databaseError("登记工作流步骤", session.CreateInBatches(&steps, 64).Error)
}

// List 返回指定流程和原发起人的最近 50 条回执。
func (r *WorkflowRunRepository) List(ctx context.Context, scope workflow.RunScope) ([]entity.WorkflowRun, error) {
	var rows []entity.WorkflowRun
	err := r.runScope(r.database.Session(ctx), scope).Order("started_at DESC, id DESC").Limit(50).Find(&rows).Error
	return rows, databaseError("读取运行历史", err)
}

// Get 使用可重复读，使运行终态和步骤检查点同属于一个快照。
func (r *WorkflowRunRepository) Get(ctx context.Context, scope workflow.RunScope) (entity.WorkflowRun, []entity.WorkflowRunStep, error) {
	var row entity.WorkflowRun
	var steps []entity.WorkflowRunStep
	var callbackErr error
	err := r.database.Session(ctx).Transaction(func(tx *gorm.DB) error {
		callbackErr = r.runScope(tx, scope).Where("id = ?", scope.ID).Take(&row).Error
		if callbackErr != nil {
			return callbackErr
		}
		callbackErr = r.steps(tx, row).Find(&steps).Error
		return callbackErr
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, nil, notFound("run_id")
	}
	return row, steps, databaseError("读取工作流回执与步骤", err)
}

// Work 读取由工作台和运行编号定位的已领取运行步骤。
func (r *WorkflowRunRepository) Work(ctx context.Context, row entity.WorkflowRun) ([]entity.WorkflowRunStep, error) {
	var steps []entity.WorkflowRunStep
	err := r.steps(r.database.Session(ctx), row).Find(&steps).Error
	return steps, databaseError("读取工作流检查点", err)
}

// runScope 将私有回执查询约束到工作台、流程及原发起人。
func (r *WorkflowRunRepository) runScope(tx *gorm.DB, scope workflow.RunScope) *gorm.DB {
	return tx.Model(&entity.WorkflowRun{}).Where("workspace_id = ? AND workflow_id = ? AND subject = ?", scope.Workspace, scope.Workflow, scope.Subject)
}

// steps 始终按步骤的持久化位置读取。
func (r *WorkflowRunRepository) steps(tx *gorm.DB, row entity.WorkflowRun) *gorm.DB {
	return tx.Model(&entity.WorkflowRunStep{}).Where("workspace_id = ? AND run_id = ?", row.WorkspaceID, row.ID).Order("position ASC")
}
