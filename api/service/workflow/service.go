// Package workflow 管理工作流定义、修订和共享目录，运行由 run 包负责。
package workflow

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	"gorm.io/gorm"
)

// DeletedRevision 表示当前定义已删除；实际保存的修订始终为正数。
const DeletedRevision = 0

// RecentRuns 只查询目录需要的本人运行摘要。
type RecentRuns interface {
	// LatestRuns 按工作台和原发起人定位每个工作流的最近回执。
	LatestRuns(ctx context.Context, workspace, subject string, workflows []string) (map[string]LatestRun, error)
}

// Service 保存工作流定义，依赖目录查询接口，不持有执行器。
type Service struct {
	db     *gorm.DB
	nodes  graph.Catalog
	recent RecentRuns
}

// NewService 装配定义和目录所需的依赖，不启动后台任务。
func NewService(db *gorm.DB, nodes graph.Catalog, recent RecentRuns) *Service {
	return &Service{db: db, nodes: nodes, recent: recent}
}
