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

// Nodes 提供服务端校验所需的精确工作节点版本。
type Nodes interface {
	// Get 读取一个工作节点版本，不替换为最新版。
	Get(context.Context, worknode.Ref) (worknode.Detail, error)
}

// Service 管理流程定义与发布版本。
type Service struct {
	db    *gorm.DB
	nodes Nodes
}

// NewService 装配流程编辑服务，不启动执行任务。
func NewService(db *gorm.DB, nodes Nodes) *Service {
	return &Service{db: db, nodes: nodes}
}

// Summary 投影可访问流程的名称、发布版本与编辑权限。
type Summary struct {
	ID       string `json:"workflow_id"`
	Name     string `json:"name"`
	Creator  string `json:"creator"`
	Latest   int    `json:"latest_version"`
	Editable bool   `json:"editable"`
}

// Detail 包含已授权的草稿或指定已发布版本。
type Detail struct {
	Summary
	Revision int   `json:"revision,omitempty"`
	Version  int   `json:"version,omitempty"`
	Graph    Graph `json:"graph"`
}

// Change 描述草稿条件写入，可在一次事务中保存并发布。
type Change struct {
	Name     string `json:"name"`
	Revision int    `json:"revision"`
	Publish  bool   `json:"publish"`
	Graph    Graph  `json:"graph"`
}

// List 隐藏其他成员未发布的流程和正在编辑的草稿名称。
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return nil, err
	}
	var rows []entity.WorkflowDefinition
	query := s.db.WithContext(ctx).Where("workspace_id = ?", actor.WorkspaceID)
	if actor.Role != "platform_admin" {
		query = query.Where("latest > 0 OR creator = ?", actor.Subject)
	}
	if err := query.Order("id DESC").Find(&rows).Error; err != nil {
		return nil, logging.DatabaseError("列举工作流", err)
	}
	items := make([]Summary, 0, len(rows))
	for _, row := range rows {
		item := summary(row, actor)
		if !item.Editable {
			release, err := s.release(ctx, actor.WorkspaceID, row.ID, row.Latest)
			if err != nil {
				return nil, err
			}
			item.Name = release.Name
		}
		items = append(items, item)
	}
	return items, nil
}

// Get 默认打开自己的草稿或其他成员的最新发布版本。
func (s *Service) Get(ctx context.Context, id string, version int) (Detail, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return Detail{}, err
	}
	row, err := findDefinition(ctx, s.db, actor.WorkspaceID, id)
	if err != nil {
		return Detail{}, err
	}
	item := Detail{Summary: summary(row, actor)}
	payload := row.Graph
	if version == 0 && !item.Editable {
		version = row.Latest
		if version == 0 {
			return Detail{}, missingDefinition()
		}
	}
	if version > 0 {
		release, err := s.release(ctx, actor.WorkspaceID, id, version)
		if err != nil {
			return Detail{}, err
		}
		payload = release.Graph
		item.Name = release.Name
		item.Version = version
	} else {
		item.Revision = row.Revision
	}
	return item, json.Unmarshal(payload, &item.Graph)
}

// Save 验证图后按原修订写入，并将发布与草稿更新原子提交。
func (s *Service) Save(ctx context.Context, id string, change Change) (Detail, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return Detail{}, err
	}
	change.Name = strings.TrimSpace(change.Name)
	if change.Name == "" || len([]rune(change.Name)) > 80 || change.Revision < 0 {
		return Detail{}, domain.Problem("INVALID_INPUT", "name", "请输入不超过 80 字的名称与有效修订")
	}
	if _, err := s.plan(ctx, change.Graph, change.Publish); err != nil {
		return Detail{}, err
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
		"workflow_id", row.ID, "revision", row.Revision, "published", change.Publish)
	return Detail{Summary: summary(row, actor), Revision: row.Revision, Graph: change.Graph}, nil
}

// saveDefinition 将状态更新与版本插入绑定在同一个事务。
func saveDefinition(ctx context.Context, tx *gorm.DB, actor auth.Identity, id string, change Change, payload []byte) (entity.WorkflowDefinition, error) {
	row := entity.WorkflowDefinition{WorkspaceID: actor.WorkspaceID, ID: domain.ID("flow_"), Creator: actor.Subject,
		Name: change.Name, Revision: 1, Graph: payload}
	if id == "" {
		if change.Revision != 0 {
			return row, definitionConflict()
		}
		if change.Publish {
			row.Latest = 1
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
		if change.Publish {
			row.Latest++
		}
		result := tx.Model(&entity.WorkflowDefinition{}).Where("workspace_id = ? AND id = ? AND revision = ?", actor.WorkspaceID, id, change.Revision).
			Updates(map[string]any{"name": row.Name, "revision": row.Revision, "latest": row.Latest, "graph": payload})
		if result.Error != nil {
			return row, logging.DatabaseError("更新工作流草稿", result.Error)
		}
		if result.RowsAffected != 1 {
			return row, definitionConflict()
		}
	}
	if change.Publish {
		release := entity.WorkflowRelease{WorkspaceID: actor.WorkspaceID, WorkflowID: row.ID, Version: row.Latest, Name: row.Name, Graph: payload}
		if err := tx.Create(&release).Error; err != nil {
			return row, logging.DatabaseError("创建工作流版本", err)
		}
	}
	return row, nil
}

// summary 计算编辑权限；版本查询另行避免草稿信息泄露。
func summary(row entity.WorkflowDefinition, actor auth.Identity) Summary {
	return Summary{ID: row.ID, Name: row.Name, Creator: row.Creator, Latest: row.Latest,
		Editable: row.Creator == actor.Subject || actor.Role == "platform_admin"}
}

// findDefinition 按工作台复合键定位流程。
func findDefinition(ctx context.Context, db *gorm.DB, workspace, id string) (entity.WorkflowDefinition, error) {
	var row entity.WorkflowDefinition
	err := db.WithContext(ctx).Where("workspace_id = ? AND id = ?", workspace, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, missingDefinition()
	}
	return row, logging.DatabaseError("读取工作流", err)
}

// release 按工作台、流程和精确版本查已发布记录。
func (s *Service) release(ctx context.Context, workspace, id string, version int) (entity.WorkflowRelease, error) {
	var row entity.WorkflowRelease
	err := s.db.WithContext(ctx).Where("workspace_id = ? AND workflow_id = ? AND version = ?", workspace, id, version).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, missingDefinition()
	}
	return row, logging.DatabaseError("读取已发布工作流", err)
}

// missingDefinition 隐藏未发布的其他成员草稿。
func missingDefinition() error {
	return domain.Problem("NOT_FOUND", "workflow_id", "未找到工作流或版本")
}

// definitionConflict 保留浏览器本地编辑，避免较旧稿覆盖服务端。
func definitionConflict() error {
	return domain.Problem("CONFLICT", "revision", "工作流草稿已变化，请重新读取后保存")
}
