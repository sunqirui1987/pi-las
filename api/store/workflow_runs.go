// 本文件保存运行、步骤与同一时刻可见的控制台状态。
package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// WorkflowRunRepository 使用回执、录制登记和算子共用的 GORM 事务边界。
type WorkflowRunRepository struct {
	database *Database
}

// NewWorkflowRunRepository 装配已初始化的数据库。
func NewWorkflowRunRepository(database *Database) *WorkflowRunRepository {
	return &WorkflowRunRepository{database: database}
}

// Create 在受理事务中固定画布并插入运行和步骤，回执失败时全部回滚。
func (r *WorkflowRunRepository) Create(
	ctx context.Context,
	row *entity.WorkflowRun,
	revision int,
	steps []entity.WorkflowRunStep,
	inputs map[string]string,
) error {
	if !r.database.InTransaction(ctx) {
		return errors.New("工作流受理需要幂等事务")
	}
	session := r.database.Session(ctx)
	if err := pinWorkflowDefinition(session, row, revision); err != nil {
		return err
	}
	if row.ResumeID != nil {
		// 工作流定义锁串行化不同幂等键，唯一索引再保护同一原运行只能出现一个后继。
		var origin entity.WorkflowRun
		err := session.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("workspace_id = ? AND workflow_id = ? AND subject = ?", row.WorkspaceID, row.WorkflowID, row.Subject).
			Where("id = ? AND status = ?", *row.ResumeID, "FAILED").
			Take(&origin).Error
		if err != nil {
			return databaseError("锁定续跑来源", err)
		}
		var count int64
		err = session.Model(&entity.WorkflowRun{}).
			Where("workspace_id = ? AND resume_id = ?", row.WorkspaceID, origin.ID).
			Count(&count).Error
		if err != nil {
			return databaseError("检查已有续跑", err)
		}
		if count != 0 {
			return domain.Problem("CONFLICT", "resume_run_id", "已有续跑记录，请查看最新运行")
		}
	}
	if err := session.Create(row).Error; err != nil {
		return databaseError("登记工作流运行", err)
	}
	for node, id := range inputs {
		input := entity.WorkflowRunInput{
			WorkspaceID: row.WorkspaceID,
			RunID:       row.ID,
			NodeID:      node,
			DatasetID:   id,
		}
		if err := session.Create(&input).Error; err != nil {
			return databaseError("登记工作流分支输入", err)
		}
	}
	if len(steps) == 0 {
		return nil
	}
	return databaseError("登记工作流步骤", session.CreateInBatches(&steps, 64).Error)
}

// pinWorkflowDefinition 锁定未删除的定义，使修订复核、快照编号及运行受理与删除串行化。
func pinWorkflowDefinition(tx *gorm.DB, row *entity.WorkflowRun, revision int) error {
	var definition entity.WorkflowDefinition
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("workspace_id = ? AND id = ? AND revision <> ?", row.WorkspaceID, row.WorkflowID, workflow.DeletedRevision).
		Take(&definition).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return notFound("workflow_id")
	}
	if err != nil {
		return databaseError("锁定运行所用的工作流定义", err)
	}
	if definition.Revision != revision {
		return domain.Problem("CONFLICT", "revision", "工作流在准备运行时已更新，请重新读取后运行")
	}
	if err := checkActiveRun(tx, flowrun.Scope{
		Workspace: row.WorkspaceID,
		Workflow:  row.WorkflowID,
		Subject:   row.Subject,
	}); err != nil {
		return err
	}
	// 快照编号独立于修订，已有快照保持原编号及引用。
	snapshot := entity.WorkflowRelease{
		WorkspaceID: row.WorkspaceID,
		WorkflowID:  row.WorkflowID,
		Version:     definition.Latest + 1,
		Name:        definition.Name,
		Graph:       definition.Graph,
	}
	if err := tx.Create(&snapshot).Error; err != nil {
		return databaseError("保存工作流运行快照", err)
	}
	updated := tx.Model(&entity.WorkflowDefinition{}).
		Where("workspace_id = ? AND id = ? AND revision = ? AND latest = ?", row.WorkspaceID, row.WorkflowID, revision, definition.Latest).
		Update("latest", snapshot.Version)
	if updated.Error != nil {
		return databaseError("更新工作流运行快照指针", updated.Error)
	}
	if updated.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "revision", "工作流在准备运行时已更新，请重新读取后运行")
	}
	row.ReleaseVersion = snapshot.Version
	return nil
}

// CheckActive 在访问录制前提示原发起人；受理事务仍在行锁下复核。
func (r *WorkflowRunRepository) CheckActive(ctx context.Context, scope flowrun.Scope) error {
	return checkActiveRun(r.database.Session(ctx), scope)
}

// checkActiveRun 只公开原发起人自己进行中的回执。
func checkActiveRun(tx *gorm.DB, scope flowrun.Scope) error {
	var active entity.WorkflowRun
	err := tx.Select("id").Where("workspace_id = ? AND workflow_id = ? AND subject = ? AND ended_at IS NULL",
		scope.Workspace, scope.Workflow, scope.Subject).Take(&active).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return databaseError("检查进行中的工作流运行", err)
	}
	problem := domain.Problem("WORKFLOW_ACTIVE", "", "这个工作流已有进行中的运行")
	problem.RunID = active.ID
	return problem
}

// 历史和进度均不取运行计划。详情与恢复才需要快照、租约和关联编号。
const (
	runProgressColumns = "id, mode, status, result_id"
	runHistoryColumns  = runProgressColumns + ", version, revision, input_id, target_node_id, code, started_at, ended_at"
)

// List 在分页前排除本人已从任务中心移除的记录，保留原回执供恢复与幂等查询。
func (r *WorkflowRunRepository) List(ctx context.Context, scope flowrun.Scope) ([]entity.WorkflowRun, error) {
	var rows []workflowRunReceipt
	err := r.receiptScope(r.database.Session(ctx), scope, runHistoryColumns).
		Where("center_batch IS NULL").Order("started_at DESC, id DESC").Limit(50).Find(&rows).Error
	if err != nil {
		return nil, databaseError("读取运行历史", err)
	}
	runs := make([]entity.WorkflowRun, 0, len(rows))
	for _, row := range rows {
		runs = append(runs, row.view())
	}
	return runs, nil
}

// LatestRuns 先过滤已隐藏的运行，再选本人每个流程最近一条可见回执。
func (r *WorkflowRunRepository) LatestRuns(
	ctx context.Context,
	workspace, subject string,
	workflows []string,
) (map[string]workflow.LatestRun, error) {
	if len(workflows) == 0 {
		return nil, nil
	}
	var rows []entity.WorkflowRun
	// PostgreSQL DISTINCT ON 在同一查询中按发起时间和编号选出每个流程的首条记录。
	err := r.database.Session(ctx).Model(&entity.WorkflowRun{}).
		Select("DISTINCT ON (workflow_id) workflow_id, status, started_at").
		Where("workspace_id = ? AND subject = ? AND workflow_id IN ? AND center_batch IS NULL", workspace, subject, workflows).
		Order("workflow_id, started_at DESC, id DESC").Find(&rows).Error
	if err != nil {
		return nil, databaseError("读取本人工作流最近运行状态", err)
	}
	latest := make(map[string]workflow.LatestRun, len(rows))
	for _, row := range rows {
		latest[row.WorkflowID] = workflow.LatestRun{
			LastRunStatus: row.Status,
			LastRunAt:     row.StartedAt,
		}
	}
	return latest, nil
}

// Get 使用可重复读，使运行终态和步骤检查点同属于一个快照。
func (r *WorkflowRunRepository) Get(ctx context.Context, scope flowrun.Scope) (entity.WorkflowRun, []entity.WorkflowRunStep, error) {
	var row workflowRunReceipt
	var steps []entity.WorkflowRunStep
	var callbackErr error
	err := r.database.Session(ctx).Transaction(func(tx *gorm.DB) error {
		callbackErr = r.receiptScope(tx, scope, (entity.WorkflowRun{}).TableName()+".*").Where("id = ?", scope.ID).Take(&row).Error
		if callbackErr != nil {
			return callbackErr
		}
		if callbackErr = r.readSteps(tx, row.WorkflowRun, &steps); callbackErr != nil {
			return callbackErr
		}
		callbackErr = readFailedTasks(tx, scope, steps)
		return callbackErr
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return entity.WorkflowRun{}, nil, notFound("run_id")
	}
	return row.view(), steps, databaseError("读取工作流回执与步骤", err)
}

// readFailedTasks 在回执快照内批量读取失败说明，排除独立任务、原始正文和上游编号。
func readFailedTasks(tx *gorm.DB, scope flowrun.Scope, steps []entity.WorkflowRunStep) error {
	failed := make(map[string]*entity.WorkflowRunStep)
	ids := make([]string, 0)
	for i := range steps {
		step := &steps[i]
		if step.Status == "FAILED" && step.TaskID != nil {
			failed[*step.TaskID] = step
			ids = append(ids, *step.TaskID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var tasks []entity.OperatorTask
	if err := tx.Select("id", "operator_id", "code", "message").
		Where("workspace_id = ? AND subject = ? AND purpose = ? AND status IN ? AND id IN ?", scope.Workspace, scope.Subject, operatortask.WorkflowTask, []string{"FAILED", "TIMEOUT"}, ids).
		Find(&tasks).Error; err != nil {
		return err
	}
	for i := range tasks {
		task := &tasks[i]
		failed[task.ID].Task = task
	}
	return nil
}

// workflowRunReceipt 保留已结算状态，并标记结果是否仍在共享目录可读。
type workflowRunReceipt struct {
	entity.WorkflowRun `gorm:"embedded"`
	ResultExists       bool
}

// view 只为仍存在的共享结果提供链接，原运行记录保留原始结果编号。
func (row workflowRunReceipt) view() entity.WorkflowRun {
	if !row.ResultExists {
		row.ResultID = ""
	}
	return row.WorkflowRun
}

// Progress 轮询只读原运行状态与结果引用，避免反复解析大规模运行快照。
func (r *WorkflowRunRepository) Progress(ctx context.Context, scope flowrun.Scope) (entity.WorkflowRun, error) {
	var row workflowRunReceipt
	err := r.receiptScope(r.database.Session(ctx), scope, runProgressColumns).Where("id = ?", scope.ID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return entity.WorkflowRun{}, notFound("run_id")
	}
	if err != nil {
		return entity.WorkflowRun{}, databaseError("读取分区运行状态", err)
	}
	return row.view(), nil
}

// receiptScope 在查询回执的同一快照核对工作台内的结果索引。
func (r *WorkflowRunRepository) receiptScope(tx *gorm.DB, scope flowrun.Scope, columns string) *gorm.DB {
	runTable := (entity.WorkflowRun{}).TableName()
	result := tx.Model(&entity.DatasetVersion{}).Select("1").
		Where("workspace_id = ? AND dataset_id = "+runTable+".result_id", scope.Workspace)
	return r.runScope(tx, scope).Select(columns+", EXISTS (?) AS result_exists", result)
}

// Work 读取由工作台和运行编号定位的已领取运行步骤。
func (r *WorkflowRunRepository) Work(ctx context.Context, row entity.WorkflowRun) ([]entity.WorkflowRunStep, error) {
	var steps []entity.WorkflowRunStep
	err := r.readSteps(r.database.Session(ctx), row, &steps)
	return steps, databaseError("读取工作流检查点", err)
}

// runScope 将私有回执查询约束到工作台、流程及原发起人。
func (r *WorkflowRunRepository) runScope(tx *gorm.DB, scope flowrun.Scope) *gorm.DB {
	return tx.Model(&entity.WorkflowRun{}).Where("workspace_id = ? AND workflow_id = ? AND subject = ?", scope.Workspace, scope.Workflow, scope.Subject)
}

// steps 始终按步骤的持久化位置读取。
func (r *WorkflowRunRepository) steps(tx *gorm.DB, row entity.WorkflowRun) *gorm.DB {
	return tx.Model(&entity.WorkflowRunStep{}).Where("workspace_id = ? AND run_id = ?", row.WorkspaceID, row.ID).Order("position ASC")
}

// Inputs 从原发起人拥有的运行中读取额外输入，不通过画布或公开编号越权查询。
func (r *WorkflowRunRepository) Inputs(
	ctx context.Context,
	scope flowrun.Scope,
	ids []string,
) (map[string]map[string]string, error) {
	values := map[string]map[string]string{}
	if len(ids) == 0 {
		return values, nil
	}
	tx := r.database.Session(ctx)
	runs := r.runScope(tx, scope).Where("id IN ?", ids).Select("id")
	var rows []entity.WorkflowRunInput
	if err := tx.Where("workspace_id = ? AND run_id IN (?)", scope.Workspace, runs).Find(&rows).Error; err != nil {
		return nil, databaseError("读取分支输入", err)
	}
	for _, input := range rows {
		if values[input.RunID] == nil {
			values[input.RunID] = map[string]string{}
		}
		values[input.RunID][input.NodeID] = input.DatasetID
	}
	return values, nil
}
