// 本文件组合共享工作流目录与当前账号的最近运行状态。
package workflow

import "context"

// DirectoryItem 将定义权限和本人运行状态分别投影到列表。
type DirectoryItem struct {
	Summary
	LastRunStatus string `json:"last_run_status,omitempty"`
}

// Directory 只读取可见定义；维护权限不扩大运行状态的读取范围。
func (s *RunService) Directory(ctx context.Context) ([]DirectoryItem, error) {
	scope, err := scopeForRun(ctx, "", "")
	if err != nil {
		return nil, err
	}
	flows, err := s.flows.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]DirectoryItem, 0, len(flows))
	ids := make([]string, 0, len(flows))
	for _, flow := range flows {
		ids = append(ids, flow.ID)
	}
	statuses, err := s.repo.LatestStatuses(ctx, scope.Workspace, scope.Subject, ids)
	if err != nil {
		return nil, err
	}
	for _, flow := range flows {
		items = append(items, DirectoryItem{Summary: flow, LastRunStatus: statuses[flow.ID]})
	}
	return items, nil
}
