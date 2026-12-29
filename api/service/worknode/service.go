// Package worknode 管理可在流程里复用的算子组合与发布版本。
package worknode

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
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"gorm.io/gorm"
)

// Catalog 查询工作台登记的算子定义。
type Catalog interface {
	// ListTasks 枚举当前工作台已登记算子。
	ListTasks(context.Context, string, string, string) ([]operator.TaskSummary, error)
	// Describe 查找一个已登记的算子。
	Describe(context.Context, string, string) (operator.TaskDefinition, error)
}

// Qualification 读取当前依赖下的算子运行资格。
type Qualification interface {
	// Available 检查已登记算子能否运行。
	Available(context.Context, string, string) (bool, error)
}

// Service 管理自定义节点以及从算子目录派生的默认节点。
type Service struct {
	db            *gorm.DB
	catalog       Catalog
	qualification Qualification
}

// NewService 装配节点服务，不读写数据库或启动后台任务。
func NewService(db *gorm.DB, catalog Catalog, qualification Qualification) *Service {
	return &Service{db: db, catalog: catalog, qualification: qualification}
}

// Ref 定位一个系统或成员节点的不可变版本。
type Ref struct {
	ID      string `json:"node_id"`
	Version int    `json:"version"`
}

// Summary 是节点库与画布可共用的发布信息，不包含别人的草稿。
type Summary struct {
	Ref
	Name      string `json:"name"`
	Creator   string `json:"creator,omitempty"`
	System    bool   `json:"system"`
	Editable  bool   `json:"editable"`
	Ready     bool   `json:"ready"`
	Steps     int    `json:"step_count"`
	BlockedBy string `json:"blocked_by,omitempty"`
}

// Detail 返回精确节点版本或经过授权的草稿内容。
type Detail struct {
	Summary
	Revision int             `json:"revision,omitempty"`
	Spec     Spec            `json:"spec"`
	Fields   []FieldContract `json:"fields"`
}

// Change 保存一份节点草稿，可同时发布；Revision 必须等于读取时的草稿修订。
type Change struct {
	Name     string `json:"name"`
	Revision int    `json:"revision"`
	Publish  bool   `json:"publish"`
	Spec     Spec   `json:"spec"`
}

// List 返回可用来查看或复用的节点，以及操作者可以编辑的草稿。
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return nil, err
	}
	tasks, err := s.catalog.ListTasks(ctx, actor.WorkspaceID, "", "")
	if err != nil {
		return nil, err
	}
	result := make([]Summary, 0, len(tasks))
	for _, task := range tasks {
		available := false
		if task.ID == TextAdapter {
			var err error
			available, err = s.qualification.Available(ctx, actor.WorkspaceID, task.ID)
			if err != nil {
				return nil, err
			}
		}
		result = append(result, systemNode(task, available).Summary)
	}
	var rows []entity.WorkNode
	query := s.db.WithContext(ctx).Where("workspace_id = ?", actor.WorkspaceID)
	if actor.Role != "platform_admin" {
		query = query.Where("latest > 0 OR creator = ?", actor.Subject)
	}
	if err := query.Order("name, id").Find(&rows).Error; err != nil {
		return nil, logging.DatabaseError("列举工作节点", err)
	}
	for _, row := range rows {
		item, err := s.describe(ctx, actor, row, row.Latest)
		if err != nil {
			return nil, err
		}
		result = append(result, item.Summary)
	}
	return result, nil
}

// Get 查询系统或成员节点；传 0 只对编辑者返回草稿。
func (s *Service) Get(ctx context.Context, ref Ref) (Detail, error) {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return Detail{}, err
	}
	if id, found := strings.CutPrefix(ref.ID, "system:"); found {
		if ref.Version != 0 && ref.Version != 1 {
			return Detail{}, missing()
		}
		item, err := s.catalog.Describe(ctx, actor.WorkspaceID, id)
		if err != nil {
			return Detail{}, err
		}
		available, err := s.available(ctx, actor.WorkspaceID, Step{OperatorID: id})
		if err != nil {
			return Detail{}, err
		}
		return systemNode(item.TaskSummary, available), nil
	}
	row, err := find(ctx, s.db, actor.WorkspaceID, ref.ID)
	if err != nil {
		return Detail{}, err
	}
	return s.describe(ctx, actor, row, ref.Version)
}

// describe 隔离草稿，且只在已发布版本中计算当前可用性。
func (s *Service) describe(ctx context.Context, actor auth.Identity, row entity.WorkNode, version int) (Detail, error) {
	editable := canEdit(actor, row.Creator)
	item := Detail{Summary: Summary{Ref: Ref{ID: row.ID, Version: version}, Name: row.Name, Creator: row.Creator, Editable: editable}}
	payload := row.Draft
	if version == 0 {
		if !editable {
			return Detail{}, missing()
		}
		item.Revision = row.Revision
	} else {
		var release entity.WorkNodeVersion
		err := s.db.WithContext(ctx).Where("workspace_id = ? AND node_id = ? AND version = ?", actor.WorkspaceID, row.ID, version).Take(&release).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Detail{}, missing()
		}
		if err != nil {
			return Detail{}, logging.DatabaseError("读取工作节点版本", err)
		}
		payload = release.Spec
		item.Name = release.Name
	}
	if err := json.Unmarshal(payload, &item.Spec); err != nil {
		return Detail{}, err
	}
	item.Steps = len(item.Spec.Steps)
	item.Fields = fieldContracts(item.Spec)
	if version == 0 {
		return item, nil
	}
	for _, step := range item.Spec.Steps {
		available, err := s.available(ctx, actor.WorkspaceID, step)
		if err != nil {
			return Detail{}, err
		}
		if !available {
			item.BlockedBy = "有算子待验证或未接入数据集"
			return item, nil
		}
	}
	item.Ready = true
	return item, nil
}

// canEdit 允许创建者或平台管理员维护成员的定义。
func canEdit(actor auth.Identity, creator string) bool {
	return actor.Subject == creator || actor.Role == "platform_admin"
}

// find 在指定工作台查找自定义工作节点，隐藏跨工作台记录。
func find(ctx context.Context, db *gorm.DB, workspace, id string) (entity.WorkNode, error) {
	var row entity.WorkNode
	err := db.WithContext(ctx).Where("workspace_id = ? AND id = ?", workspace, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, missing()
	}
	return row, logging.DatabaseError("读取工作节点", err)
}

// missing 不泄露草稿存在性或其他工作台的记录。
func missing() error {
	return domain.Problem("NOT_FOUND", "node_id", "未找到工作节点或版本")
}
