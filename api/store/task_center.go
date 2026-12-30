// 本文件汇总现有回执并维护本人列表可见性，执行器和结算仍由各自的仓储维护。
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

// taskSources 对两类摘要始终限定工作台和发起人，排除客户任务及工作流内部子任务。
func taskSources(db *gorm.DB, scope taskcenter.Scope, filter taskcenter.Filter) (*gorm.DB, *gorm.DB) {
	operators := db.Model(&entity.OperatorTask{}).
		Where("workspace_id = ? AND subject = ? AND purpose = ?", scope.Workspace, scope.Subject, operatortask.ConsoleTask).
		Where("center_batch IS NULL")
	workflows := db.Model(&entity.WorkflowRun{}).Table((&entity.WorkflowRun{}).TableName()+" AS run").
		Joins("JOIN "+(&entity.WorkflowRelease{}).TableName()+" AS release ON release.workspace_id = run.workspace_id AND release.workflow_id = run.workflow_id AND release.version = run.version").
		Where("run.workspace_id = ? AND run.subject = ? AND run.center_batch IS NULL", scope.Workspace, scope.Subject)
	if filter.Query != "" {
		operators = operators.Where("(operator_id IN ? OR strpos(lower(operator_id),lower(?)) > 0)", filter.Operators, filter.Query)
		workflows = workflows.Where("strpos(lower(release.name),lower(?)) > 0", filter.Query)
	}
	return operators, workflows
}

// statusTotal 是单个任务来源按原始执行状态分组后的数量。
type statusTotal struct {
	Status string
	Total  int64
}

// countStatuses 在分页和分类前统计，隔离 GORM 语句以免影响后续字段投影。
func countStatuses(query *gorm.DB, column string, counts *taskcenter.Counts) error {
	var rows []statusTotal
	err := query.Session(&gorm.Session{}).Select(column + " AS status, count(*) AS total").Group(column).Find(&rows).Error
	if err != nil {
		return err
	}
	for _, row := range rows {
		switch row.Status {
		case "PENDING", "RUNNING":
			counts.Active += row.Total
		case "COMPLETED":
			counts.Completed += row.Total
		case "FAILED", "TIMEOUT":
			counts.Failed += row.Total
		}
	}
	return nil
}

// Recent 先按关键词统计全部分类，再按分类和游标读取各来源至多一页加一条。
func (r *TaskCenterRepository) Recent(ctx context.Context, scope taskcenter.Scope, filter taskcenter.Filter, before taskcenter.Cursor, limit int) ([]taskcenter.Summary, taskcenter.Counts, error) {
	operators, workflows := taskSources(r.database.Session(ctx), scope, filter)
	var counts taskcenter.Counts
	if err := countStatuses(operators, "status", &counts); err != nil {
		return nil, counts, databaseError("读取任务中心算子摘要", err)
	}
	if err := countStatuses(workflows, "run.status", &counts); err != nil {
		return nil, counts, databaseError("读取任务中心工作流摘要", err)
	}
	if len(filter.Statuses) > 0 {
		operators = operators.Where("status IN ?", filter.Statuses)
		workflows = workflows.Where("run.status IN ?", filter.Statuses)
	}
	var tasks, runs []taskcenter.Summary
	operators = operators.Select("id, purpose AS kind, operator_id AS resource_id, status, submitted_at")
	workflows = workflows.Select("run.id, run.workflow_id AS resource_id, run.status, run.started_at AS submitted_at, release.name")
	if err := receiptPage(operators, "submitted_at", "id", before, limit).Find(&tasks).Error; err != nil {
		return nil, counts, databaseError("读取任务中心算子摘要", err)
	}
	if err := receiptPage(workflows, "run.started_at", "run.id", before, limit).Find(&runs).Error; err != nil {
		return nil, counts, databaseError("读取任务中心工作流摘要", err)
	}
	if err := r.fillProgress(ctx, scope, runs); err != nil {
		return nil, counts, err
	}
	return append(tasks, runs...), counts, nil
}

// runProgress 只汇总已授权运行的步骤数量，不返回输入、输出或子任务编号。
type runProgress struct {
	RunID     string
	Steps     int64
	Completed int64
}

// fillProgress 仅对已按本人范围筛出的当页运行做一次聚合，不逐行调取详情。
func (r *TaskCenterRepository) fillProgress(ctx context.Context, scope taskcenter.Scope, runs []taskcenter.Summary) error {
	if len(runs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(runs))
	byID := make(map[string]*taskcenter.Summary, len(runs))
	for i := range runs {
		runs[i].Kind = taskcenter.WorkflowRun
		ids = append(ids, runs[i].ID)
		byID[runs[i].ID] = &runs[i]
	}
	var rows []runProgress
	// PostgreSQL 的条件聚合同时得到总步数与已完成步数。
	err := r.database.Session(ctx).Model(&entity.WorkflowRunStep{}).
		Select("run_id, count(*) AS steps, count(*) FILTER (WHERE status = ?) AS completed", "COMPLETED").
		Where("workspace_id = ? AND run_id IN ?", scope.Workspace, ids).
		Group("run_id").Find(&rows).Error
	if err != nil {
		return databaseError("汇总任务中心工作流步骤", err)
	}
	for _, row := range rows {
		run := byID[row.RunID]
		run.Steps = row.Steps
		run.CompletedSteps = row.Completed
	}
	return nil
}

// ChangeVisibility 在同一幂等事务内按工作台、本人、用途、终态及原批次条件更新。
// 列表搜索使用同一子查询，外层再次限制范围，防止并发清理覆盖其它批次。
func (r *TaskCenterRepository) ChangeVisibility(ctx context.Context, scope taskcenter.Scope, change taskcenter.Visibility) (int64, error) {
	db := r.database.Session(ctx)
	operators, workflows := taskSources(db, scope, change.Filter)
	tasks := db.Model(&entity.OperatorTask{}).Where("purpose = ?", operatortask.ConsoleTask)
	runs := db.Model(&entity.WorkflowRun{})
	var batch *string
	if !change.Restore {
		batch = &change.Batch
		if change.Filter.Query != "" {
			tasks = tasks.Where("id IN (?)", operators.Select("id"))
			runs = runs.Where("id IN (?)", workflows.Select("run.id"))
		}
	}
	var count int64
	for _, query := range []*gorm.DB{tasks, runs} {
		query = query.Where("workspace_id = ? AND subject = ?", scope.Workspace, scope.Subject).
			Where("status IN ?", []string{"COMPLETED", "FAILED", "TIMEOUT"})
		if change.Restore {
			query = query.Where("center_batch = ?", change.Batch)
		} else {
			query = query.Where("center_batch IS NULL")
			if change.ID != "" {
				query = query.Where("id = ?", change.ID)
			}
			if len(change.Filter.Statuses) > 0 {
				query = query.Where("status IN ?", change.Filter.Statuses)
			}
		}
		result := query.Update("center_batch", batch)
		if result.Error != nil {
			return 0, databaseError("更新任务中心列表可见性", result.Error)
		}
		count += result.RowsAffected
	}
	return count, nil
}

// receiptPage 使用仓储固定的列名构造稳定的时间与编号排序，游标值始终绑定参数。
func receiptPage(query *gorm.DB, timeColumn, idColumn string, before taskcenter.Cursor, limit int) *gorm.DB {
	id := idColumn + ` COLLATE "C"`
	if before.ID != "" {
		query = query.Where("("+timeColumn+", "+id+") < (?, ?)", before.SubmittedAt, before.ID)
	}
	return query.Order(timeColumn + " DESC, " + id + " DESC").Limit(limit)
}
