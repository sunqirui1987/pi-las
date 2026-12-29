// 本文件只读汇总现有回执，执行器和结算仍由各自的仓储维护。
package store

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/taskcenter"
	"gorm.io/gorm"
)

// TaskCenterRepository 使用 GORM 读取列表所需的最小字段集。
type TaskCenterRepository struct {
	database *Database
}

// NewTaskCenterRepository 复用已有回执所在的 PostgreSQL 连接。
func NewTaskCenterRepository(database *Database) *TaskCenterRepository {
	return &TaskCenterRepository{database: database}
}

// Recent 为两个来源分别应用同一游标和原发起人范围。
func (r *TaskCenterRepository) Recent(ctx context.Context, scope taskcenter.Scope, before taskcenter.Cursor, limit int) ([]taskcenter.Summary, error) {
	items := make([]taskcenter.Summary, 0, 2*limit)
	var tasks []taskcenter.Summary
	operators := r.database.Session(ctx).Model(&entity.OperatorTask{}).
		Select("id, purpose AS kind, operator_id AS resource_id, status, submitted_at").
		Where("workspace_id = ? AND subject = ? AND purpose = ?", scope.Workspace, scope.Subject, operatortask.ConsoleTask)
	if err := receiptPage(operators, "submitted_at", "id", before, limit).Find(&tasks).Error; err != nil {
		return nil, databaseError("读取任务中心算子摘要", err)
	}
	var runs []taskcenter.Summary
	workflows := r.database.Session(ctx).Model(&entity.WorkflowRun{}).Table((&entity.WorkflowRun{}).TableName()+" AS run").
		Select("run.id, run.workflow_id AS resource_id, run.status, run.started_at AS submitted_at, release.name").
		Joins("JOIN "+(&entity.WorkflowRelease{}).TableName()+" AS release ON release.workspace_id = run.workspace_id AND release.workflow_id = run.workflow_id AND release.version = run.version").
		Where("run.workspace_id = ? AND run.subject = ?", scope.Workspace, scope.Subject)
	if err := receiptPage(workflows, "run.started_at", "run.id", before, limit).Find(&runs).Error; err != nil {
		return nil, databaseError("读取任务中心工作流摘要", err)
	}
	for i := range runs {
		runs[i].Kind = taskcenter.WorkflowRun
	}
	items = append(items, tasks...)
	return append(items, runs...), nil
}

// receiptPage 使用仓储固定的列名构造稳定的时间与编号排序，游标值始终绑定参数。
func receiptPage(query *gorm.DB, timeColumn, idColumn string, before taskcenter.Cursor, limit int) *gorm.DB {
	id := idColumn + ` COLLATE "C"`
	if before.ID != "" {
		query = query.Where("("+timeColumn+", "+id+") < (?, ?)", before.SubmittedAt, before.ID)
	}
	return query.Order(timeColumn + " DESC, " + id + " DESC").Limit(limit)
}
