// 本文件只读取已发布深度步骤的私有产物，以及受工作台隔离的预览索引。
package store

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DepthTask 从完整运行回溯到实际提交的任务。复用和续跑不生成新任务号，先沿固定的节点产物找源运行。
// 用原始样本与修订定位，允许同一条示范在追加后更换序号。
func (r *DatasetRepository) DepthTask(ctx context.Context, workspace string, key dataset.DepthSelection) (dataset.DepthTask, error) {
	var task dataset.DepthTask
	err := r.database.Session(ctx).Raw(`
 WITH RECURSIVE lineage AS (
   SELECT r.workspace_id, r.id, r.resume_id, r.subject, r.workflow_id, s.episode, s.task_id, s.artifact_id
   FROM pilas_workflow_runs r JOIN pilas_workflow_run_steps s ON s.workspace_id=r.workspace_id AND s.run_id=r.id
   WHERE r.workspace_id=? AND r.id=? AND r.status='COMPLETED' AND r.mode='all'
     AND s.node_id=? AND s.output_field=? AND s.operator_id='las_video_depth' AND s.status='COMPLETED'
     AND (r.snapshot->'samples'->(s.episode::int)->>'sample_id')=?
     AND (r.snapshot->'samples'->(s.episode::int)->>'input_revision')=?
   UNION
   SELECT r.workspace_id, r.id, r.resume_id, r.subject, r.workflow_id, s.episode, s.task_id, s.artifact_id
   FROM lineage l
   LEFT JOIN pilas_workflow_node_results a ON a.workspace_id=l.workspace_id AND a.id=l.artifact_id AND a.episode=l.episode
   JOIN pilas_workflow_runs r ON r.workspace_id=l.workspace_id AND r.id=COALESCE(a.run_id,l.resume_id)
     AND r.subject=l.subject AND r.workflow_id=l.workflow_id
   JOIN pilas_workflow_run_steps s ON s.workspace_id=r.workspace_id AND s.run_id=r.id
   WHERE l.task_id IS NULL AND s.episode=l.episode AND s.node_id=? AND s.output_field=? AND s.operator_id='las_video_depth'
 )
 SELECT t.id,t.output FROM lineage l JOIN pilas_operator_tasks t ON t.workspace_id=l.workspace_id AND t.id=l.task_id AND t.subject=l.subject
 WHERE t.operator_id='las_video_depth' AND t.status='COMPLETED' AND t.purpose='workflow'
 `, workspace, key.Run, key.Node, key.Field, key.Sample, key.Revision, key.Node, key.Field).Scan(&task).Error
	if err != nil {
		return task, databaseError("查询深度预览来源", err)
	}
	if task.ID == "" {
		return task, notFound("annotation")
	}
	return task, nil
}

func (r *DatasetRepository) DepthPreview(ctx context.Context, workspace, task string) (entity.CloudFile, bool, error) {
	var preview entity.DepthPreview
	err := r.database.Session(ctx).Where("workspace_id = ? AND task_id = ?", workspace, task).Take(&preview).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return entity.CloudFile{}, false, nil
	}
	return preview.File, err == nil, databaseError("读取深度预览索引", err)
}

func (r *DatasetRepository) SaveDepthPreview(ctx context.Context, preview entity.DepthPreview) error {
	return databaseError("登记深度预览索引", r.database.Session(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&preview).Error)
}
