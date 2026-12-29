// 本文件以条件更新和事务保存节点草稿、发布不可变版本。
package worknode

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
)

// Save 创建或按修订保存工作节点；只有已验证的精确步骤才能发布。
func (s *Service) Save(ctx context.Context, id string, change Change) (Detail, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return Detail{}, err
	}
	name := strings.TrimSpace(change.Name)
	if name == "" || len([]rune(name)) > 80 || change.Revision < 0 {
		return Detail{}, domain.Problem("INVALID_INPUT", "name", "请输入不超过 80 字的名称与有效的草稿修订")
	}
	if err := s.validate(ctx, actor.WorkspaceID, change.Spec, change.Publish); err != nil {
		return Detail{}, err
	}
	payload, err := json.Marshal(change.Spec)
	if err != nil {
		return Detail{}, err
	}
	var row entity.WorkNode
	var callbackErr error
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, callbackErr = saveNode(ctx, tx, actor.WorkspaceID, actor.Subject, actor.Role, id, name, payload, change)
		return callbackErr
	})
	if err := logging.DatabaseTransactionError("保存工作节点", err, callbackErr); err != nil {
		return Detail{}, err
	}
	logging.FromContext(ctx).InfoContext(ctx, "worknode.saved", "workspace_id", actor.WorkspaceID,
		"actor_id", actor.Subject, "work_node_id", row.ID, "revision", row.Revision, "published", change.Publish)
	result := Detail{Summary: Summary{Ref: Ref{ID: row.ID}, Name: row.Name, Creator: row.Creator, Editable: true, Steps: len(change.Spec.Steps)},
		Revision: row.Revision, Spec: change.Spec, Fields: fieldContracts(change.Spec)}
	if change.Publish {
		result.Version = row.Latest
		result.Ready = true
	}
	return result, nil
}

// saveNode 以原修订保护发布序号；版本插入失败会回滚草稿更新。
func saveNode(ctx context.Context, tx *gorm.DB, workspace, subject, role, id, name string, payload []byte, change Change) (entity.WorkNode, error) {
	row := entity.WorkNode{WorkspaceID: workspace, Creator: subject, Name: name, Draft: payload, Revision: 1}
	if id == "" {
		if change.Revision != 0 {
			return row, conflict()
		}
		row.ID = domain.ID("node_")
		if change.Publish {
			row.Latest = 1
		}
		if err := tx.Create(&row).Error; err != nil {
			return row, logging.DatabaseError("创建工作节点草稿", err)
		}
	} else {
		var err error
		row, err = find(ctx, tx, workspace, id)
		if err != nil {
			return row, err
		}
		if row.Creator != subject && role != "platform_admin" {
			return row, missing()
		}
		if row.Revision != change.Revision {
			return row, conflict()
		}
		row.Revision++
		row.Name = name
		if change.Publish {
			row.Latest++
		}
		result := tx.Model(&entity.WorkNode{}).Where("workspace_id = ? AND id = ? AND revision = ?", workspace, id, change.Revision).
			Updates(map[string]any{"name": name, "draft": payload, "revision": row.Revision, "latest": row.Latest})
		if result.Error != nil {
			return row, logging.DatabaseError("更新工作节点草稿", result.Error)
		}
		if result.RowsAffected != 1 {
			return row, conflict()
		}
	}
	if change.Publish {
		release := entity.WorkNodeVersion{WorkspaceID: workspace, NodeID: row.ID, Version: row.Latest, Name: name, Spec: payload}
		if err := tx.Create(&release).Error; err != nil {
			return row, logging.DatabaseError("发布工作节点版本", err)
		}
	}
	return row, nil
}

// conflict 提醒编辑者保留当前输入并刷新服务端草稿修订。
func conflict() error {
	return domain.Problem("CONFLICT", "revision", "工作节点草稿已变化，请重新读取后保存")
}
