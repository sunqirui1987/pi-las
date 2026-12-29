// 本文件只在指定账号和流程的运行中查询已提交节点产物。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"gorm.io/gorm"
)

// FindArtifact 仅返回同一工作台、发起人、流程、节点和 Episode 的实际产物。
func (r *WorkflowRunRepository) FindArtifact(ctx context.Context, key workflow.CacheKey) (*entity.WorkflowNodeResult, error) {
	var result entity.WorkflowNodeResult
	runs := r.runScope(r.database.Session(ctx), key.Scope).Select("id")
	err := r.database.Session(ctx).Where("workspace_id = ? AND node_id = ? AND episode = ? AND fingerprint = ? AND run_id IN (?)",
		key.Scope.Workspace, key.NodeID, key.Episode, key.Fingerprint, runs).
		Order("completed_at DESC, id DESC").Take(&result).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, databaseError("读取节点缓存产物", err)
	}
	return &result, nil
}

// SaveArtifact 写入不可变的完整产物，必须与最后一步结算在同一事务中调用。
func (r *WorkflowRunRepository) SaveArtifact(ctx context.Context, result entity.WorkflowNodeResult) error {
	if !r.database.InTransaction(ctx) {
		return errors.New("节点产物结算需要编排事务")
	}
	return databaseError("保存完整节点产物", r.database.Session(ctx).Create(&result).Error)
}

// readSteps 按本次运行固定的引用读取已授权产物；命中步骤不另存输出副本。
func (r *WorkflowRunRepository) readSteps(tx *gorm.DB, run entity.WorkflowRun, steps *[]entity.WorkflowRunStep) error {
	if err := r.steps(tx, run).Find(steps).Error; err != nil {
		return err
	}
	ids := make([]string, 0)
	for _, step := range *steps {
		if step.ArtifactID != nil && step.TaskID == nil {
			ids = append(ids, *step.ArtifactID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	scope := workflow.RunScope{Workspace: run.WorkspaceID, Workflow: run.WorkflowID, Subject: run.Subject}
	runs := r.runScope(tx, scope).Select("id")
	var results []entity.WorkflowNodeResult
	if err := tx.Where("workspace_id = ? AND id IN ? AND run_id IN (?)", run.WorkspaceID, ids, runs).Find(&results).Error; err != nil {
		return err
	}
	values := make(map[string]map[string]workflow.OutputValue, len(results))
	artifacts := make(map[string]entity.WorkflowNodeResult, len(results))
	for _, result := range results {
		artifacts[result.ID] = result
		var fields []workflow.OutputValue
		if err := json.Unmarshal(result.Outputs, &fields); err != nil {
			return err
		}
		values[result.ID] = make(map[string]workflow.OutputValue, len(fields))
		for _, field := range fields {
			values[result.ID][field.Field] = field
		}
	}
	for index, step := range *steps {
		if step.ArtifactID == nil || step.TaskID != nil {
			continue
		}
		value, found := values[*step.ArtifactID][step.OutputField]
		result := artifacts[*step.ArtifactID]
		if !found || value.Type != worknode.TextType || result.NodeID != step.NodeID || result.Episode != step.Episode {
			return fmt.Errorf("固定产物与该节点 Episode 的已提交字段不一致")
		}
		(*steps)[index].OutputText = value.Text
	}
	return nil
}
