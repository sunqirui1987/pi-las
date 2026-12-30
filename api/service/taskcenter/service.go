// Package taskcenter 汇总本人可见的执行回执，不参与任务受理与执行。
package taskcenter

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

const (
	pageSize = 20
	// WorkflowRun 区分父工作流运行与独立算子回执。
	WorkflowRun = "workflow"
)

var receiptID = regexp.MustCompile(`^(task|run)_[0-9a-f]{32}$`)

// Summary 只包含列表所需的回执和原业务资源引用。
type Summary struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"`
	ResourceID     string    `json:"resource_id"`
	Name           string    `json:"name,omitempty"`
	Status         string    `json:"status"`
	SubmittedAt    time.Time `json:"submitted_at"`
	Steps          int64     `json:"steps,omitempty"`
	CompletedSteps int64     `json:"completed_steps,omitempty"`
}

// Page 提供按固定顺序读取的摘要及下一页游标。
type Page struct {
	Counts Counts    `json:"counts"`
	Items  []Summary `json:"items"`
	Next   string    `json:"next_cursor,omitempty"`
}

// Cursor 以受理时间和平台编号共同定位分页边界。
type Cursor struct {
	SubmittedAt time.Time
	ID          string
}

// Scope 从已认证会话构造，调用方不能指定操作者或用途。
type Scope struct {
	Workspace string
	Subject   string
}

// Repository 按本人范围读取摘要并维护列表可见性。
type Repository interface {
	// Recent 分别读取两类受限回执，每类最多 limit 条，均位于游标之后。
	Recent(ctx context.Context, scope Scope, filter Filter, before Cursor, limit int) ([]Summary, Counts, error)
	// ChangeVisibility 在回执事务内标记或恢复两类已结束任务。
	ChangeVisibility(ctx context.Context, scope Scope, change Visibility) (int64, error)
}

// Service 应用工作台权限并把各类任务合并成同一条时间线。
type Service struct {
	repository Repository
	catalog    *operator.TaskCatalog
}

// NewService 注入摘要读取和算子名称来源。
func NewService(repository Repository, catalog *operator.TaskCatalog) *Service {
	return &Service{repository: repository, catalog: catalog}
}

// List 读取当前账号发起的工作流与独立算子运行。
func (s *Service) List(ctx context.Context, token, group, query string) (Page, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Page{}, err
	}
	before, err := parseCursor(token)
	if err != nil {
		return Page{}, err
	}
	scope := Scope{Workspace: actor.WorkspaceID, Subject: actor.Subject}
	filter, err := s.filter(ctx, scope, group, query)
	if err != nil {
		return Page{}, err
	}
	items, counts, err := s.repository.Recent(ctx, scope, filter, before, pageSize+1)
	if err != nil {
		return Page{}, err
	}
	slices.SortFunc(items, func(a, b Summary) int {
		if order := b.SubmittedAt.Compare(a.SubmittedAt); order != 0 {
			return order
		}
		return cmp.Compare(b.ID, a.ID)
	})
	page := Page{Items: items, Counts: counts}
	if len(items) > pageSize {
		page.Items = items[:pageSize]
		last := page.Items[pageSize-1]
		page.Next = last.SubmittedAt.UTC().Format(time.RFC3339Nano) + "~" + last.ID
	}
	if err := s.labelOperators(ctx, actor.WorkspaceID, page.Items); err != nil {
		return Page{}, err
	}
	return page, nil
}

// labelOperators 只读取当前目录，保留已下架算子的原始编号以查回执。
func (s *Service) labelOperators(ctx context.Context, workspace string, items []Summary) error {
	if !slices.ContainsFunc(items, func(item Summary) bool { return item.Kind != WorkflowRun }) {
		return nil
	}
	catalog, err := s.catalog.ListTasks(ctx, workspace, "", "")
	if err != nil {
		return err
	}
	names := make(map[string]string, len(catalog))
	for _, definition := range catalog {
		names[definition.ID] = definition.Name
	}
	for i := range items {
		if items[i].Kind != WorkflowRun {
			items[i].Name = names[items[i].ResourceID]
		}
	}
	return nil
}

// parseCursor 校验外部游标；游标只调整排序边界，不改变读取范围。
func parseCursor(token string) (Cursor, error) {
	if token == "" {
		return Cursor{}, nil
	}
	stamp, id, found := strings.Cut(token, "~")
	if found && len(stamp) <= len(time.RFC3339Nano) && receiptID.MatchString(id) {
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err == nil && !at.IsZero() {
			return Cursor{SubmittedAt: at, ID: id}, nil
		}
	}
	return Cursor{}, domain.Problem("INVALID_INPUT", "cursor", "任务列表游标无效")
}
