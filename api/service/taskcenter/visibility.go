// 本文件定义任务分类、名称搜索与仅影响本人列表的清理策略。
package taskcenter

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// Counts 按搜索条件统计所有页；排队计入运行中，超时计入失败。
type Counts struct {
	Active    int64 `json:"active"`
	Completed int64 `json:"completed"`
	Failed    int64 `json:"failed"`
}

// Filter 只允许使用已知分类和按当前目录匹配的算子编号。
type Filter struct {
	Statuses  []string
	Query     string
	Operators []string
}

// HideRequest 单条按回执编号删除，批量按明确的分类与搜索范围清空。
type HideRequest struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	Query string `json:"query"`
	Count int64  `json:"count"`
}

// Batch 记录一次清理的服务端编号与影响数量。
type Batch struct {
	ID    string `json:"batch"`
	Count int64  `json:"count"`
}

// Visibility 只更新回执的任务中心批次，不能改变执行状态。
type Visibility struct {
	Filter  Filter
	ID      string
	Batch   string
	Restore bool
}

var batchID = regexp.MustCompile("^hide_[0-9a-f]{32}$")

// filter 统一解析列表与清空条件，搜索词按普通文本匹配。
func (s *Service) filter(ctx context.Context, scope Scope, group, query string) (Filter, error) {
	filter := Filter{Query: strings.TrimSpace(query)}
	if !utf8.ValidString(query) || len(query) > 512 || strings.ContainsRune(query, 0) {
		return Filter{}, domain.Problem("INVALID_INPUT", "query", "任务搜索词无效")
	}
	switch group {
	case "", "all":
	case "active":
		filter.Statuses = []string{"PENDING", "RUNNING"}
	case "completed":
		filter.Statuses = []string{"COMPLETED"}
	case "failed":
		filter.Statuses = []string{"FAILED", "TIMEOUT"}
	default:
		return Filter{}, domain.Problem("INVALID_INPUT", "group", "任务分类无效")
	}
	if filter.Query == "" {
		return filter, nil
	}
	catalog, err := s.catalog.ListTasks(ctx, scope.Workspace, filter.Query, "")
	if err != nil {
		return Filter{}, err
	}
	for _, item := range catalog {
		if strings.Contains(strings.ToLower(item.Name), strings.ToLower(filter.Query)) {
			filter.Operators = append(filter.Operators, item.ID)
		}
	}
	return filter, nil
}

// Hide 只允许显式指定单条或某个分类，避免空请求误清列表。
func (s *Service) Hide(ctx context.Context, input HideRequest) (Batch, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Batch{}, err
	}
	if input.ID != "" {
		if !receiptID.MatchString(input.ID) || input.Group != "" || input.Query != "" || input.Count != 1 {
			return Batch{}, domain.Problem("INVALID_INPUT", "id", "请指定一条已结束任务")
		}
	} else if input.Group == "" || input.Group == "active" || input.Count < 1 {
		return Batch{}, domain.Problem("INVALID_INPUT", "group", "请确认要清空的分类和数量")
	}
	scope := Scope{Workspace: actor.WorkspaceID, Subject: actor.Subject}
	filter, err := s.filter(ctx, scope, input.Group, input.Query)
	if err != nil {
		return Batch{}, err
	}
	change := Visibility{Filter: filter, ID: input.ID, Batch: domain.ID("hide_")}
	return s.apply(ctx, scope, change, input.Count)
}

// Restore 只能恢复同一发起人、同一工作台仍属于该批次的终态行。
func (s *Service) Restore(ctx context.Context, input Batch) (Batch, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Batch{}, err
	}
	if !batchID.MatchString(input.ID) || input.Count < 1 {
		return Batch{}, domain.Problem("INVALID_INPUT", "batch", "撤销批次无效")
	}
	scope := Scope{Workspace: actor.WorkspaceID, Subject: actor.Subject}
	return s.apply(ctx, scope, Visibility{Batch: input.ID, Restore: true}, input.Count)
}

// apply 数量与确认时不符则把错误返回幂等事务，连同两类更新一起回滚。
func (s *Service) apply(ctx context.Context, scope Scope, change Visibility, expected int64) (Batch, error) {
	count, err := s.repository.ChangeVisibility(ctx, scope, change)
	if err != nil {
		return Batch{}, err
	}
	if count != expected {
		return Batch{}, domain.Problem("CONFLICT", "count", "任务列表已变化，请刷新后重新确认")
	}
	return Batch{ID: change.Batch, Count: count}, nil
}
