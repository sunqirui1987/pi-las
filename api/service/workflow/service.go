package workflow

import "context"

// Draft 是可编辑副本，Revision 用于拒绝旧页面覆盖，Latest 指向最后保存的版本。
type Draft struct {
	ID       string `json:"workflow_id"`
	Name     string `json:"name"`
	Revision int    `json:"revision"`
	Latest   int    `json:"latest_version"`
	Graph    Graph  `json:"graph"`
}

// Version 绑定不会被后续编辑影响的可执行图。
type Version struct {
	ID     string `json:"workflow_id"`
	Number int    `json:"version"`
	Graph  Graph  `json:"graph"`
}

// Repository 以明确工作台范围读写工作流，版本分配和修订更新由持久化层保证原子性。
type Repository interface {
	// InsertWorkflow 在指定范围创建工作流和初始草稿。
	InsertWorkflow(context.Context, string, Draft) error
	// Workflow 按指定范围及标识读取当前草稿与修订。
	Workflow(context.Context, string, string) (Draft, error)
	// Workflows 返回指定范围的工作流草稿列表。
	Workflows(context.Context, string) ([]Draft, error)
	// ReplaceDraft 以旧修订为条件写入新草稿，阻止并发提交覆盖已有编辑。
	ReplaceDraft(context.Context, string, Draft) error
	// RenameWorkflow 按范围更新指定工作流名称，不修改业务图。
	RenameWorkflow(context.Context, string, string, string) error
	// DeleteWorkflow 按范围标记工作流已删除，保留既有版本和执行引用。
	DeleteWorkflow(context.Context, string, string) error
	// InsertVersion 持锁分配版本号；指定正数修订时复查草稿，版本和最新指针一起提交。
	InsertVersion(context.Context, string, string, Graph, int) (Version, error)
	// WorkflowVersion 在指定范围按工作流及版本号读取不可变的图。
	WorkflowVersion(context.Context, string, string, int) (Version, error)
}

// WorkflowService 处理草稿与发布，共用图校验，不持有 HTTP 会话或数据库连接。
type WorkflowService struct {
	repository Repository
	catalog    Catalog
}

// NewWorkflowService 注入工作流仓储和公开算子目录；调用方负责装配这两项依赖。
func NewWorkflowService(repository Repository, catalog Catalog) *WorkflowService {
	return &WorkflowService{
		repository: repository,
		catalog:    catalog,
	}
}
