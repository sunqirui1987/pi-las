// 本文件仅持久化不可变训练接入清单，业务数据下载另行实时授权。
package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/training"
	"gorm.io/gorm"
)

// TrainingRepository 沿用工作台和幂等回执的事务边界。
type TrainingRepository struct {
	database *Database
}

// NewTrainingRepository 注入现有数据库。
func NewTrainingRepository(database *Database) *TrainingRepository {
	return &TrainingRepository{database: database}
}

// storedPlan 将不可变业务参数和私有对象引用分开，禁止将引用序列化到客户协议。
type storedPlan struct {
	training.Plan
	Object entity.CloudFile `json:"cloud_file"`
}

// Create 在回执事务内登记已核验的七牛清单。
func (r *TrainingRepository) Create(ctx context.Context, actor auth.Identity, plan training.Plan) error {
	body, err := json.Marshal(storedPlan{Plan: plan, Object: plan.File})
	if err != nil {
		return err
	}
	row := entity.TrainingPlan{
		ID:          plan.ID,
		WorkspaceID: actor.WorkspaceID,
		Subject:     actor.Subject,
		CreatedAt:   plan.CreatedAt,
		Manifest:    body,
	}
	if err := r.database.Session(ctx).Create(&row).Error; err != nil {
		return databaseError("保存训练接入计划", err)
	}
	return nil
}

// Plans 读取本人最近二十条或精确编号。历史记录不会赋予新的录制读取权限。
func (r *TrainingRepository) Plans(ctx context.Context, actor auth.Identity, id string) ([]training.Plan, error) {
	var rows []entity.TrainingPlan
	query := r.database.Session(ctx).Where("workspace_id = ? AND subject = ?", actor.WorkspaceID, actor.Subject)
	if id != "" {
		query = query.Where("id = ?", id)
	}
	if err := query.Order("created_at DESC, id DESC").Limit(20).Find(&rows).Error; err != nil {
		return nil, databaseError("查询训练接入计划", err)
	}
	plans := make([]training.Plan, len(rows))
	for i, row := range rows {
		var record storedPlan
		if err := json.Unmarshal(row.Manifest, &record); err != nil {
			return nil, databaseError("解析训练接入计划", err)
		}
		plans[i] = record.Plan
		plans[i].File = record.Object
	}
	return plans, nil
}

// Published 按已认证的工作台和发布编号查询。
func (r *TrainingRepository) Published(ctx context.Context, actor auth.Identity, id string) (training.Plan, string, error) {
	var row entity.TrainingPlan
	err := r.database.Session(ctx).Select("subject", "manifest").Where("workspace_id = ? AND id = ?", actor.WorkspaceID, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return training.Plan{}, "", notFound("plan_id")
	}
	if err != nil {
		return training.Plan{}, "", databaseError("查询训练发布", err)
	}
	var plan storedPlan
	if err := json.Unmarshal(row.Manifest, &plan); err != nil {
		return training.Plan{}, "", databaseError("解析训练发布", err)
	}
	plan.Plan.File = plan.Object
	return plan.Plan, row.Subject, nil
}

// Delete 只删除操作人自己的发布及其授权，不改动来源数据集。
func (r *TrainingRepository) Delete(ctx context.Context, actor auth.Identity, id string) error {
	change := r.database.Session(ctx).Where("workspace_id = ? AND subject = ? AND id = ?", actor.WorkspaceID, actor.Subject, id).
		Delete(&entity.TrainingPlan{})
	if change.Error != nil {
		return databaseError("删除训练发布", change.Error)
	}
	if change.RowsAffected != 1 {
		return notFound("plan_id")
	}
	return nil
}
