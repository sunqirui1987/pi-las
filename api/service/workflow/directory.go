// 本文件只为当前成员组合工作流缩略图和最近运行。
package workflow

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
)

// PreviewNode 只公开已保存的位置和连线使用的实例编号，不携带参数或绑定。
type PreviewNode struct {
	ID string  `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
}

// GraphPreview 只包含目录绘图所需的字段，输入与输出端点由画布统一定位。
type GraphPreview struct {
	Preview *graph.PreviewPosition `json:"preview,omitempty"`
	Nodes   []PreviewNode          `json:"nodes"`
	Edges   []graph.Edge           `json:"edges"`
}

// LatestRun 保持最近一次本人运行的状态和发起时间来自同一回执。
type LatestRun struct {
	LastRunStatus string    `json:"last_run_status,omitempty"`
	LastRunAt     time.Time `json:"last_run_at,omitzero"`
}

// DirectoryItem 分别展示共享定义和本人运行摘要。
type DirectoryItem struct {
	Summary
	LatestRun
	Preview GraphPreview `json:"preview"`
}

// List 从共享定义直接提取缩略图，避免为每张卡片读取完整详情。
func (s *Service) List(ctx context.Context) ([]DirectoryItem, error) {
	actor, err := auth.RequireMember(ctx)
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
		item := DirectoryItem{Summary: summary(row)}
		if err := json.Unmarshal(row.Graph, &item.Preview); err != nil {
			return nil, logging.Diagnose(err, logging.Failure{
				Component: "workflow",
				Operation: "read_preview",
				Reason:    "invalid_graph",
			})
		}
		items = append(items, item)
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	latest, err := s.recent.LatestRuns(ctx, actor.WorkspaceID, actor.Subject, ids)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].LatestRun = latest[items[i].ID]
	}
	// 按卡片上当前成员可见的最近运行时间倒排，未运行的工作流排在最后，同一时刻保持编号顺序。
	slices.SortStableFunc(items, func(a, b DirectoryItem) int {
		return b.LastRunAt.Compare(a.LastRunAt)
	})
	return items, nil
}
