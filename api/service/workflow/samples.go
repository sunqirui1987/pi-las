// 本文件只供样例导入命令复用已校验的画布，不改变控制台导入副本的语义。
package workflow

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
)

// EnsureSamples 复用同名同图的共享定义，缺失项一次提交。串行化隔离防止并发命令同时补建。
func (s *Service) EnsureSamples(ctx context.Context, content string) ([]Detail, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	items, err := s.inspectImport(ctx, []string{content}, nil)
	if err != nil {
		return nil, err
	}
	for i, item := range items {
		if item.preview.Problem != "" || item.preview.Draft != "" {
			return nil, transferProblem(i, "样例未通过工作流契约或拓扑检查")
		}
	}
	details := make([]Detail, 0, len(items))
	var callbackErr error
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i, item := range items {
			var row entity.WorkflowDefinition
			row, callbackErr = ensureSample(ctx, tx, actor, item, i+1)
			if callbackErr != nil {
				return callbackErr
			}
			details = append(details, Detail{
				Summary:  summary(row),
				Revision: row.Revision,
				Graph:    item.change.Graph,
			})
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err := logging.DatabaseTransactionError("登记样例工作流", err, callbackErr); err != nil {
		return nil, err
	}
	for _, item := range details {
		logging.FromContext(ctx).InfoContext(ctx, "test_data.workflow_ready", "workflow_id", item.ID, "revision", item.Revision)
	}
	return details, nil
}

// ensureSample 由 PostgreSQL 比较 JSONB，忽略对象字段顺序并保留数字精度。已有画布不自动改写。
func ensureSample(ctx context.Context, tx *gorm.DB, actor auth.Identity, item importItem, number int) (entity.WorkflowDefinition, error) {
	var matches []entity.WorkflowDefinition
	err := tx.Select("id", "name", "revision", "creator").
		Where("workspace_id = ? AND name = ? AND revision > 0", actor.WorkspaceID, item.change.Name).
		Limit(2).Find(&matches).Error
	if err != nil {
		return entity.WorkflowDefinition{}, logging.DatabaseError("查询样例工作流", err)
	}
	if len(matches) == 0 {
		return saveDefinition(ctx, tx, actor, "", item.change, item.payload)
	}
	if len(matches) == 1 {
		var count int64
		err = tx.Model(&entity.WorkflowDefinition{}).
			Where("workspace_id = ? AND id = ? AND graph = ?", actor.WorkspaceID, matches[0].ID, string(item.payload)).
			Count(&count).Error
		if err != nil {
			return entity.WorkflowDefinition{}, logging.DatabaseError("比对样例画布", err)
		}
		if count == 1 {
			return matches[0], nil
		}
	}
	return entity.WorkflowDefinition{}, domain.Problem("CONFLICT", "name", fmt.Sprintf("第 %d 条样例存在同名不同画布或多个副本，请先重命名已有工作流", number))
}
