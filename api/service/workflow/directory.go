// 本文件组合共享工作流缩略图与当前账号的最近运行摘要。
package workflow

import (
	"context"
	"time"
)

// PreviewNode 只公开已保存的位置和连线使用的实例编号，不携带参数或绑定。
type PreviewNode struct {
	ID string  `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
}

// GraphPreview 只包含目录绘图所需的字段，输入与输出端点由画布统一定位。
type GraphPreview struct {
	Nodes []PreviewNode `json:"nodes"`
	Edges []Edge        `json:"edges"`
}

// LatestRun 保持最近一次本人运行的状态和发起时间来自同一回执。
type LatestRun struct {
	LastRunStatus string    `json:"last_run_status,omitempty"`
	LastRunAt     time.Time `json:"last_run_at,omitzero"`
}

// DirectoryItem 分别展示共享定义、维护权限和本人运行摘要。
type DirectoryItem struct {
	Summary
	LatestRun
	Preview GraphPreview `json:"preview"`
}

// Directory 只读取可见定义，维护权限不扩大运行摘要的读取范围。
func (s *RunService) Directory(ctx context.Context) ([]DirectoryItem, error) {
	scope, err := scopeForRun(ctx, "", "")
	if err != nil {
		return nil, err
	}
	items, err := s.flows.List(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	latest, err := s.repo.LatestRuns(ctx, scope.Workspace, scope.Subject, ids)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].LatestRun = latest[items[i].ID]
	}
	return items, nil
}
