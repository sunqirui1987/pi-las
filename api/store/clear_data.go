// 本文件为交互维护命令限定清理范围，不操作采集、账号、配置或云端对象。
package store

import (
	"context"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// ClearData 只删除当前工作台的四类数据。按外键从子表到父表排列，新表不会自动纳入。
func (d *Database) ClearData(ctx context.Context) error {
	targets := []schema.Tabler{
		&entity.TrainingPlan{},
		&entity.DatasetPartition{}, &entity.DatasetBatch{},
		&entity.WorkflowRunStep{}, &entity.WorkflowNodeResult{}, &entity.WorkflowRunInput{},
		&entity.WorkflowRun{}, &entity.WorkflowRelease{}, &entity.WorkflowDefinition{},
		&entity.DepthPreview{}, &entity.OperatorTask{},
		&entity.DatasetVersionSource{}, &entity.DatasetVersion{}, &entity.DatasetLabelRevision{},
		&entity.Dataset{}, &entity.DatasetFile{}, &entity.ConversionTask{}, &entity.Recording{},
	}
	return d.Transaction(ctx, func(ctx context.Context) error {
		tx := d.Session(ctx)
		// 与写请求保持回执在前的加锁顺序，防止检查后又有任务被领取或提交。
		tables := []string{entity.Receipt{}.TableName()}
		for _, target := range targets {
			tables = append(tables, target.TableName())
		}
		if err := tx.Exec("LOCK TABLE " + strings.Join(tables, ", ") + " IN EXCLUSIVE MODE").Error; err != nil {
			return databaseError("锁定待清理数据", err)
		}
		if err := checkClearable(tx); err != nil {
			return err
		}
		// 采集登记返回的是数据集编号，保留其余采集操作的幂等回执。
		err := tx.Where("workspace_id = ?", domain.WorkspaceID).
			Where("operation IN ? OR operation LIKE 'dataset.%' OR operation LIKE 'operator.submit.%' OR operation LIKE 'training.%'",
				[]string{"capture.register", "workflow.run", "task_center.hide", "task_center.restore"}).
			Delete(&entity.Receipt{}).Error
		if err != nil {
			return databaseError("清理业务回执", err)
		}
		for _, target := range targets {
			if err := tx.Where("workspace_id = ?", domain.WorkspaceID).Delete(target).Error; err != nil {
				return databaseError("清理工作台业务数据", err)
			}
		}
		return nil
	})
}

// checkClearable 拒绝清理尚未结算的任务，避免后台继续写回已删除的资源。
func checkClearable(tx *gorm.DB) error {
	var busy bool
	err := tx.Raw(`SELECT EXISTS (
        SELECT 1 FROM pilas_operator_tasks WHERE workspace_id = ? AND status IN ('PENDING','RUNNING')
        UNION ALL SELECT 1 FROM pilas_workflow_runs WHERE workspace_id = ? AND ended_at IS NULL
        UNION ALL SELECT 1 FROM pilas_conversion_tasks WHERE workspace_id = ? AND state IN ('QUEUED','RUNNING')
        UNION ALL SELECT 1 FROM pilas_dataset_partitions WHERE workspace_id = ? AND next_at IS NOT NULL
    )`, domain.WorkspaceID, domain.WorkspaceID, domain.WorkspaceID, domain.WorkspaceID).Scan(&busy).Error
	if err != nil {
		return databaseError("检查未完成任务", err)
	}
	if busy {
		return errors.New("有排队或运行中的任务，请等待任务结束后再清理。未删除数据。")
	}
	return nil
}
