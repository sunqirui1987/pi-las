// 本文件维护模型测试的隔离查询、租约状态和发布条件。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// completeModelTestBinding 是查询、结果发布和任务领取共用的真实数据集绑定范围。
const completeModelTestBinding = "dataset_id <> '' AND sample_id <> '' AND input_revision <> '' AND camera_key <> '' AND snapshot_id <> '' AND target_connection_id <> '' AND target_bucket <> '' AND target_prefix <> ''"

// currentModelTests 将模型测试限制到当前公开的 PLATFORM 数据集算子版本。
func currentModelTests(query *gorm.DB) (*gorm.DB, error) {
	versions, err := currentOperatorVersions(query.Session(&gorm.Session{NewDB: true}).Model(&entity.OperatorVersion{}).
		Select("project, operator_id, version"), "")
	if err != nil {
		return nil, err
	}
	return query.Where("(project, operator_id, version) IN (?)", versions), nil
}

// ModelTestRepository 复用回执事务，不在数据库事务内调用上游。
type ModelTestRepository struct {
	database *Database
	grants   *KodoRepository
}

// NewModelTestRepository 接入共享事务上下文。
func NewModelTestRepository(database *Database, grants *KodoRepository) *ModelTestRepository {
	return &ModelTestRepository{database: database, grants: grants}
}

// Enqueue 插入已通过权限及版本验证的测试。
func (r *ModelTestRepository) Enqueue(ctx context.Context, run entity.ModelTestRun) error {
	if err := r.database.Session(ctx).Create(&run).Error; err != nil {
		return databaseError("受理模型测试", err)
	}
	return nil
}

// Get 同时检查工作空间、调用身份、版本和测试标识。
func (r *ModelTestRepository) Get(ctx context.Context, identity auth.Identity, id, version, testID string) (entity.ModelTestRun, error) {
	var run entity.ModelTestRun
	query, err := currentModelTests(r.database.Session(ctx).Model(&entity.ModelTestRun{}))
	if err != nil {
		return entity.ModelTestRun{}, err
	}
	err = query.Where("project = ? AND id = ? AND operator_id = ? AND version = ? AND created_by = ?",
		identity.ProjectID, testID, id, version, identity.Subject).Where(completeModelTestBinding).Take(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return entity.ModelTestRun{}, notFound("test_id")
	}
	if err != nil {
		return entity.ModelTestRun{}, databaseError("查询模型测试", err)
	}
	return run, nil
}

// Results 只读取同管理员已提交的可读隔离测试修订；列表取最近 100 项。
func (r *ModelTestRepository) Results(ctx context.Context, identity auth.Identity, id string) ([]entity.ModelTestRun, error) {
	var rows []entity.ModelTestRun
	query, err := currentModelTests(r.database.Session(ctx).Model(&entity.ModelTestRun{}))
	if err != nil {
		return nil, err
	}
	query = query.Where("project = ? AND created_by = ? AND status = ? AND result IS NOT NULL",
		identity.ProjectID, identity.Subject, modeltest.Succeeded).Where(completeModelTestBinding)
	if id != "" {
		query = query.Where("id = ?", id)
	} else {
		query = query.Order("created_at DESC, id").Limit(100)
	}
	if err := query.Find(&rows).Error; err != nil {
		return nil, databaseError("查找隔离测试结果", err)
	}
	return rows, nil
}

// Claim 仅领取待处理或过期任务，数据库时间决定租约有效性。
func (r *ModelTestRepository) Claim(ctx context.Context, duration time.Duration) (*entity.ModelTestRun, error) {
	var run entity.ModelTestRun
	err := r.database.Transaction(ctx, func(ctx context.Context) error {
		tx, scopeErr := currentModelTests(r.database.Session(ctx).Model(&entity.ModelTestRun{}))
		if scopeErr != nil {
			return scopeErr
		}
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("project = ? AND (status = ? OR (status IN ? AND lease_until <= clock_timestamp()))",
				domain.WorkspaceID, modeltest.Queued, []string{modeltest.Running, modeltest.Writing}).
			Where(completeModelTestBinding).
			Order("created_at, id").Take(&run).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return databaseError("领取模型测试", err)
		}
		token := domain.ID("lease_")
		status := modeltest.Running
		if run.Phase == modeltest.Writing {
			status = modeltest.Writing
		}
		// 行锁由当前事务持有；用同一事务的新语句更新，避免携带领取查询的 FROM 和锁子句。
		update := r.database.Session(ctx).Model(&entity.ModelTestRun{}).
			Where("project = ? AND id = ? AND status = ?", run.Project, run.ID, run.Status).
			Updates(map[string]any{
				"status": status, "lease_token": token,
				"lease_until": gorm.Expr("clock_timestamp() + (? * interval '1 millisecond')", duration.Milliseconds()),
			})
		if err := modelTestChange(update, "更新模型测试租约"); err != nil {
			return err
		}
		run.Status = status
		run.LeaseToken = token
		return nil
	})
	if err != nil || run.ID == "" {
		return nil, err
	}
	return &run, nil
}

// StartCreate 持久化会话创建预约和这次连接修订。
func (r *ModelTestRepository) StartCreate(ctx context.Context, run *entity.ModelTestRun, revision string) error {
	if err := r.move(ctx, run, modeltest.Pending, modeltest.Creating, map[string]any{"connection_revision": revision}); err != nil {
		return err
	}
	run.ConnectionRevision = revision
	return nil
}

// Bind 记录原会话；之后恢复必须使用此会话。
func (r *ModelTestRepository) Bind(ctx context.Context, run *entity.ModelTestRun, session string) error {
	if err := r.move(ctx, run, modeltest.Creating, modeltest.Bound, map[string]any{"session_id": session}); err != nil {
		return err
	}
	run.SessionID = session
	return nil
}

// StartSend 在发送前记录预约，阻止恢复自动重发。
func (r *ModelTestRepository) StartSend(ctx context.Context, run *entity.ModelTestRun) error {
	return r.move(ctx, run, modeltest.Bound, modeltest.Sending, map[string]any{})
}

// SaveMessage 持久化上游回执，查询结果时用其定位本轮消息。
func (r *ModelTestRepository) SaveMessage(ctx context.Context, run *entity.ModelTestRun, message string) error {
	if err := r.move(ctx, run, modeltest.Sending, modeltest.Posted, map[string]any{"message_id": message}); err != nil {
		return err
	}
	run.MessageID = message
	return nil
}

// move 要求租约与前一阶段匹配，过期进程不能发起下一次写入。
func (r *ModelTestRepository) move(ctx context.Context, run *entity.ModelTestRun, from, to string, updates map[string]any) error {
	updates["phase"] = to
	result := r.leased(ctx, *run).Where("phase = ?", from).Updates(updates)
	if err := modelTestChange(result, "保存模型测试检查点"); err != nil {
		return err
	}
	run.Phase = to
	return nil
}

// StartWrite 持久化已确认的标签；恢复写回不会创建会话或再次提交证据。
func (r *ModelTestRepository) StartWrite(ctx context.Context, run *entity.ModelTestRun, label string) error {
	if run.Phase != modeltest.Posted && run.Phase != modeltest.Sending {
		return domain.Problem("CONFLICT", "test_id", "模型测试尚未确认派发")
	}
	if err := r.move(ctx, run, run.Phase, modeltest.Writing, map[string]any{"status": modeltest.Writing, "label": label}); err != nil {
		return err
	}
	run.Status = modeltest.Writing
	run.Label = label
	return nil
}

// Finish 仅在当前授权和租约都有效时提交隔离快照；撤销与结果发布通过行锁串行化。
func (r *ModelTestRepository) Finish(ctx context.Context, run entity.ModelTestRun, output *dataset.TestRevision, failure string) error {
	if failure != "" {
		return r.settle(ctx, run, modeltest.Failed, failure, nil)
	}
	if run.Phase != modeltest.Writing || output == nil || output.Reference.DatasetID != run.ID || output.Reference.SnapshotID == "" ||
		output.Reference.Format != dataset.LeRobotV3 || output.Reference.EpisodeCount != 1 {
		return domain.Problem("CONFLICT", "test_id", "测试没有通过验证的隔离结果")
	}
	body, err := json.Marshal(output)
	if err != nil {
		return err
	}
	return r.database.Transaction(ctx, func(ctx context.Context) error {
		// 对象回读在事务之外完成。事务只锁定决定是否可发布的账号与授权。
		err := r.lockPublication(ctx, run, output.Location)
		var problem *domain.Error
		if errors.As(err, &problem) && (problem.Code == "NO_ALLOWED_ROUTE" || problem.Code == "FORBIDDEN") {
			return r.settle(ctx, run, modeltest.Failed, problem.Code, nil)
		}
		if err != nil {
			return err
		}
		if err := activateOperator(ctx, r.database.Session(ctx), run.Project, run.OperatorID, run.Version, operator.ManagedAgentKind); err != nil {
			return err
		}
		return r.settle(ctx, run, modeltest.Succeeded, "", json.RawMessage(body))
	})
}

// lockPublication 锁定上游来源、当前结果区与管理员，避免已撤销的绑定通过发布。
func (r *ModelTestRepository) lockPublication(ctx context.Context, run entity.ModelTestRun, location kodo.Location) error {
	identity, err := modeltest.Identity(ctx)
	if err != nil || identity.Subject != run.CreatedBy || identity.ProjectID != run.Project {
		return domain.Problem("FORBIDDEN", "test_id", "操作人已无法发布测试结果")
	}
	var user entity.User
	err = r.database.Session(ctx).Select("id").Clauses(clause.Locking{Strength: "SHARE"}).
		Where("id = ? AND role = ? AND disabled = ?", run.CreatedBy, account.PlatformAdmin, false).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.Problem("FORBIDDEN", "test_id", "操作人已无法发布测试结果")
	}
	if err != nil {
		return databaseError("锁定测试操作人", err)
	}
	if err := r.lockInputGrant(ctx, identity, run); err != nil {
		return err
	}
	root, err := r.grants.ResultLocation(ctx, run.Project, run.TargetConnectionID, true)
	if err != nil {
		return err
	}
	if root.Bucket != run.TargetBucket || root.Prefix != run.TargetPrefix || !kodo.IsTestLocation(root, location) ||
		location.Prefix != root.Prefix+kodo.TestDirectory+run.ID+"/"+run.LeaseToken+"/" {
		return kodo.NoReadRoute()
	}
	return nil
}

// lockInputGrant 固定原始共享目录或上一个隔离结果的实际读授权，禁止改用其他授权。
func (r *ModelTestRepository) lockInputGrant(ctx context.Context, identity auth.Identity, run entity.ModelTestRun) error {
	if strings.HasPrefix(run.DatasetID, "mt_") {
		runs, err := r.Results(ctx, identity, run.DatasetID)
		if err != nil {
			return err
		}
		if len(runs) != 1 {
			return kodo.NoReadRoute()
		}
		var input dataset.TestRevision
		if err := json.Unmarshal(runs[0].Result, &input); err != nil || input.Reference.SnapshotID != run.SnapshotID {
			return kodo.NoReadRoute()
		}
		root, err := r.grants.ResultLocation(ctx, run.Project, input.Location.ConnectionID, true)
		if err != nil {
			return err
		}
		if !kodo.IsTestLocation(root, input.Location) {
			return kodo.NoReadRoute()
		}
		return nil
	}
	return r.grants.lockSnapshotLocation(ctx, run.Project, run.SnapshotID, run.DatasetID)
}

// settle 用租约及阶段限制状态更新。失败明确存 SQL NULL，防止隔离读取误把 JSON null 当作结果。
func (r *ModelTestRepository) settle(ctx context.Context, run entity.ModelTestRun, status, failure string, body any) error {
	update := r.leased(ctx, run).Where("phase = ?", run.Phase).Updates(map[string]any{
		"status": status, "result": body, "failure_code": failure, "lease_token": "", "lease_until": nil,
	})
	return modelTestChange(update, "提交模型测试结果")
}

// leased 为所有检查点与结算提供同一租约条件。
func (r *ModelTestRepository) leased(ctx context.Context, run entity.ModelTestRun) *gorm.DB {
	return r.database.Session(ctx).Model(&entity.ModelTestRun{}).
		Where("project = ? AND id = ? AND status = ? AND lease_token = ? AND lease_until > clock_timestamp()",
			run.Project, run.ID, run.Status, run.LeaseToken)
}

// modelTestChange 统一处理过期租约和数据库错误。
func modelTestChange(result *gorm.DB, operation string) error {
	if result.Error != nil {
		return databaseError(operation, result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "test_id", "模型测试租约或阶段已变化")
	}
	return nil
}
