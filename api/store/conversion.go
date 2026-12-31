// 本文件负责录制修订去重、转换租约和结算。外部读取均在业务层事务外完成。
package store

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// artifactID 将直接引用目录映射为可空外键。
func artifactID(location storage.Location) *string {
	if location.Artifact == "" {
		return nil
	}
	return &location.Artifact
}

// artifactValue 从可空外键恢复内部产物引用。
func artifactValue(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

// queueConversion 在登记事务中按修订创建一次任务，已发布版本只引用既有文件。
func (r *DatasetRepository) queueConversion(ctx context.Context, workspace string, loc storage.Location, format string) error {
	if loc.Artifact == "" || format == entity.DatasetFormat {
		return nil
	}
	if !r.database.InTransaction(ctx) {
		return errors.New("录制转换必须和登记一起提交")
	}
	db := r.database.Session(ctx)
	if err := lockRecordingRoot(readableKodoConnections(ctx, db, workspace), loc.Original()); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return storage.NoReadRoute()
		}
		return err
	}
	source := entity.Recording{
		WorkspaceID:  workspace,
		ID:           loc.Artifact,
		Format:       format,
		ConnectionID: loc.ConnectionID,
		Bucket:       loc.Bucket,
		Prefix:       loc.Prefix,
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&source).Error; err != nil {
		return databaseError("保存录制来源", err)
	}
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	task := entity.ConversionTask{
		Subject:     actor.Subject,
		WorkspaceID: workspace,
		Revision:    loc.Artifact,
		State:       dataset.Queued,
		QueuedAt:    time.Now().UTC(),
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&task).Error; err != nil {
		return databaseError("创建录制转换任务", err)
	}
	return nil
}

// loadConversions 批量读取登记对应的状态，列表查询不读取产物正文。
func (r *DatasetRepository) loadConversions(ctx context.Context, workspace string, items []*dataset.Dataset) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.Location.Artifact)
	}
	var tasks []entity.ConversionTask
	err := r.database.Session(ctx).Preload("Input", "workspace_id = ?", workspace).
		Where("workspace_id = ? AND revision IN ?", workspace, ids).Find(&tasks).Error
	if err != nil {
		return databaseError("读取录制转换状态", err)
	}
	states := make(map[string]*dataset.Conversion, len(tasks))
	for _, task := range tasks {
		states[task.Revision] = &dataset.Conversion{
			Format:   task.Input.Format,
			State:    task.State,
			Attempts: task.Attempts,
			Failure:  task.Failure,
			Revision: task.Revision,
		}
	}
	for _, item := range items {
		item.Conversion = states[item.Location.Artifact]
		if item.Conversion == nil {
			return conversionConflict()
		}
		if item.Conversion.State == dataset.Ready {
			count := 1
			item.Episodes = &count
		} else {
			item.Format = item.Conversion.Format
		}
	}
	return nil
}

// conversionConflict 拒绝过期领取者、重复重试和已换绑的旧请求。
func conversionConflict() error {
	return domain.Problem("CONFLICT", "conversion", "录制或转换任务已变化，请刷新数据集")
}

// ClaimConversion 按入队时间领取并锁定一条待办，崩溃后仅过期租约可被替换。
func (r *DatasetRepository) ClaimConversion(ctx context.Context, workspace string, now, until time.Time) (*dataset.ConversionJob, error) {
	var job *dataset.ConversionJob
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		var row entity.ConversionTask
		err := db.Clauses(clause.Locking{Strength: "UPDATE",
			Options: "SKIP LOCKED"}).
			Where("workspace_id = ? AND (state = ? OR (state = ? AND lease_until <= ?))", workspace, dataset.Queued, dataset.Running, now).
			Order("queued_at ASC, revision ASC").Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return databaseError("领取录制转换", err)
		}
		var source entity.Recording
		if err := db.Where("workspace_id = ? AND revision = ?", workspace, row.Revision).Take(&source).Error; err != nil {
			return databaseError("读取录制来源", err)
		}
		lease := domain.ID("lease_")
		result := db.Model(&entity.ConversionTask{}).Where("workspace_id = ? AND revision = ? AND state = ? AND lease = ?", workspace, row.Revision, row.State, row.Lease).
			Updates(map[string]any{"state": dataset.Running, "lease": lease, "lease_until": until, "attempts": row.Attempts + 1})
		if result.Error != nil {
			return databaseError("更新转换租约", result.Error)
		}
		if result.RowsAffected != 1 {
			return conversionConflict()
		}
		job = &dataset.ConversionJob{
			Subject:   row.Subject,
			Workspace: workspace,
			Revision:  row.Revision,
			Format:    source.Format,
			Lease:     lease,
			Attempt:   row.Attempts + 1,
			Location: storage.Location{
				ConnectionID: source.ConnectionID,
				Bucket:       source.Bucket,
				Prefix:       source.Prefix,
			},
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return job, nil
}

// FinishConversion 按租约条件更新并写入已核验的文件索引，任何文件失败会回滚整个发布事务。
func (r *DatasetRepository) FinishConversion(ctx context.Context, job dataset.ConversionJob, files map[string]entity.CloudFile, failure string) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		state := dataset.Ready
		if failure != "" {
			state = dataset.Failed
		} else {
			if len(files) == 0 {
				return conversionConflict()
			}
			if err := lockRecordingRoot(readableKodoConnections(tx, db, job.Workspace), job.Location); err != nil {
				return err
			}
		}
		result := db.Model(&entity.ConversionTask{}).
			Where("workspace_id = ? AND revision = ? AND state = ? AND lease = ? AND lease_until > ?", job.Workspace, job.Revision, dataset.Running, job.Lease, time.Now().UTC()).
			Updates(map[string]any{"state": state, "lease": "", "lease_until": nil, "failure": failure})
		if result.Error != nil {
			return databaseError("结算录制转换", result.Error)
		}
		if result.RowsAffected != 1 {
			return conversionConflict()
		}
		if state == dataset.Ready {
			return saveDatasetFiles(db, job, files)
		}
		return nil
	})
}

// RetryConversion 在回执事务内复核当前登记和授权，不允许成员重置就绪或运行中的任务。
func (r *DatasetRepository) RetryConversion(ctx context.Context, workspace, id, revision string) error {
	db := r.database.Session(ctx)
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	var item entity.Dataset
	err = db.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("workspace_id = ? AND id = ? AND artifact_id = ?", workspace, id, revision).Take(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return conversionConflict()
	}
	if err != nil {
		return databaseError("读取重试录制", err)
	}
	loc := datasetFromEntity(item).Location.Original()
	if err := lockRecordingRoot(readableKodoConnections(ctx, db, workspace), loc); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return storage.NoReadRoute()
		}
		return err
	}
	result := db.Model(&entity.ConversionTask{}).Where("workspace_id = ? AND revision = ? AND state = ?", workspace, revision, dataset.Failed).
		Updates(map[string]any{"subject": actor.Subject, "state": dataset.Queued, "queued_at": time.Now().UTC(), "failure": ""})
	if result.Error != nil {
		return databaseError("重试录制转换", result.Error)
	}
	if result.RowsAffected != 1 {
		return conversionConflict()
	}
	return nil
}
