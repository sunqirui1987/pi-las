// Package workflow 管理共享的流程编排、执行及版本边界。
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"gorm.io/gorm"
)

// DeletedRevision 表示当前定义已删除；实际保存的修订始终为正数。
const DeletedRevision = 0

// Nodes 提供服务端校验所需的精确工作节点版本。
type Nodes interface {
	// Get 读取一个工作节点版本，不替换为最新版。
	Get(context.Context, worknode.Ref) (worknode.Detail, error)
}

// Service 管理当前流程定义。
type Service struct {
	db    *gorm.DB
	nodes Nodes
}

// NewService 装配流程编辑服务，不启动执行任务。
func NewService(db *gorm.DB, nodes Nodes) *Service {
	return &Service{db: db, nodes: nodes}
}

// Summary 投影可访问流程的名称与维护权限。
type Summary struct {
	ID        string `json:"workflow_id"`
	Name      string `json:"name"`
	Creator   string `json:"creator"`
	Deletable bool   `json:"deletable"`
	Editable  bool   `json:"editable"`
}

// Detail 包含共享工作台最后保存的定义。
type Detail struct {
	Summary
	Revision int   `json:"revision"`
	Graph    Graph `json:"graph"`
}

// Change 描述工作流条件写入。
type Change struct {
	Name     string `json:"name"`
	Revision int    `json:"revision"`
	Graph    Graph  `json:"graph"`
}

// List 从共享定义直接提取缩略图，避免为每张卡片读取完整详情。
func (s *Service) List(ctx context.Context) ([]DirectoryItem, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return nil, err
	}
	var rows []entity.WorkflowDefinition
	if err := s.db.WithContext(ctx).Where("workspace_id = ? AND revision <> ?", actor.WorkspaceID, DeletedRevision).
		Order("id DESC").Find(&rows).Error; err != nil {
		return nil, logging.DatabaseError("列举工作流", err)
	}
	items := make([]DirectoryItem, 0, len(rows))
	for _, row := range rows {
		item := DirectoryItem{Summary: summary(row, actor)}
		if err := json.Unmarshal(row.Graph, &item.Preview); err != nil {
			return nil, logging.Diagnose(err, logging.Failure{
				Component: "workflow",
				Operation: "read_preview",
				Reason:    "invalid_graph",
			})
		}
		items = append(items, item)
	}
	return items, nil
}

// Get 返回当前工作台最后保存的定义与修订。
func (s *Service) Get(ctx context.Context, id string) (Detail, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return Detail{}, err
	}
	row, err := findDefinition(ctx, s.db, actor.WorkspaceID, id)
	if err != nil {
		return Detail{}, err
	}
	item := Detail{Summary: summary(row, actor), Revision: row.Revision}
	if err := json.Unmarshal(row.Graph, &item.Graph); err != nil {
		return Detail{}, err
	}
	return item, nil
}

// Save 验证画布后按原修订保存，允许流程暂未连通。
func (s *Service) Save(ctx context.Context, id string, change Change) (Detail, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return Detail{}, err
	}
	change.Name = strings.TrimSpace(change.Name)
	if change.Name == "" || len([]rune(change.Name)) > 80 || change.Revision < 0 {
		return Detail{}, domain.Problem("INVALID_INPUT", "name", "请输入不超过 80 字的名称与有效修订")
	}
	if _, _, err := indexGraph(change.Graph); err != nil {
		return Detail{}, err
	}
	for i, node := range change.Graph.Nodes {
		item, err := s.nodes.Get(ctx, node.Ref)
		if err != nil {
			return Detail{}, err
		}
		if err := validateBindings(node, item.Spec); err != nil {
			return Detail{}, err
		}
		change.Graph.Nodes[i].Name = item.Name
	}
	payload, err := json.Marshal(change.Graph)
	if err != nil {
		return Detail{}, err
	}
	var row entity.WorkflowDefinition
	var callbackErr error
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, callbackErr = saveDefinition(ctx, tx, actor, id, change, payload)
		return callbackErr
	})
	if err := logging.DatabaseTransactionError("保存工作流", err, callbackErr); err != nil {
		return Detail{}, err
	}
	logging.FromContext(ctx).InfoContext(ctx, "workflow.saved", "workspace_id", actor.WorkspaceID, "actor_id", actor.Subject,
		"workflow_id", row.ID, "revision", row.Revision)
	return Detail{Summary: summary(row, actor), Revision: row.Revision, Graph: change.Graph}, nil
}

// saveDefinition 只更新定义字段，不覆盖受理事务维护的快照指针。
func saveDefinition(ctx context.Context, tx *gorm.DB, actor auth.Identity, id string, change Change, payload []byte) (entity.WorkflowDefinition, error) {
	row := entity.WorkflowDefinition{WorkspaceID: actor.WorkspaceID, ID: domain.ID("flow_"), Creator: actor.Subject,
		Name: change.Name, Revision: 1, Graph: payload}
	if id == "" {
		if change.Revision != 0 {
			return row, definitionConflict()
		}
		if err := tx.Create(&row).Error; err != nil {
			return row, logging.DatabaseError("创建工作流", err)
		}
	} else {
		var err error
		row, err = findDefinition(ctx, tx, actor.WorkspaceID, id)
		if err != nil {
			return row, err
		}
		if !summary(row, actor).Editable {
			return row, missingDefinition()
		}
		if row.Revision != change.Revision {
			return row, definitionConflict()
		}
		row.Revision++
		row.Name = change.Name
		result := tx.Model(&entity.WorkflowDefinition{}).Where("workspace_id = ? AND id = ? AND revision = ?", actor.WorkspaceID, id, change.Revision).
			Updates(map[string]any{"name": row.Name, "revision": row.Revision, "graph": payload})
		if result.Error != nil {
			return row, logging.DatabaseError("更新工作流", result.Error)
		}
		if result.RowsAffected != 1 {
			return row, definitionConflict()
		}
	}
	return row, nil
}

// summary 按工作流创建人和当前平台角色计算编辑及删除权限。
func summary(row entity.WorkflowDefinition, actor auth.Identity) Summary {
	editable := row.Creator == actor.Subject || actor.Role == "platform_admin"
	return Summary{ID: row.ID, Name: row.Name, Creator: row.Creator, Editable: editable, Deletable: editable}
}

// findDefinition 按工作台复合键定位未删除的流程定义。
func findDefinition(ctx context.Context, db *gorm.DB, workspace, id string) (entity.WorkflowDefinition, error) {
	var row entity.WorkflowDefinition
	err := db.WithContext(ctx).Where("workspace_id = ? AND id = ? AND revision <> ?", workspace, id, DeletedRevision).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, missingDefinition()
	}
	return row, logging.DatabaseError("读取工作流", err)
}

// release 按工作台、流程和编号读取不可变运行快照。
func (s *Service) release(ctx context.Context, workspace, id string, version int) (entity.WorkflowRelease, error) {
	var row entity.WorkflowRelease
	err := s.db.WithContext(ctx).Where("workspace_id = ? AND workflow_id = ? AND version = ?", workspace, id, version).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, missingDefinition()
	}
	return row, logging.DatabaseError("读取工作流运行快照", err)
}

// missingDefinition 对不存在或无维护权限的工作流返回相同错误。
func missingDefinition() error {
	return domain.Problem("NOT_FOUND", "workflow_id", "未找到工作流")
}

// definitionConflict 防止旧修订覆盖保存结果或启动运行。
func definitionConflict() error {
	return domain.Problem("CONFLICT", "revision", "工作流已变化，请重新读取后再试")
}
