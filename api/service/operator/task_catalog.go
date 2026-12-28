// 本文件管理启动时注册到内存的实现；PostgreSQL 只登记工作空间可见的算子 ID。
package operator

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// Registry 读取工作空间登记。它不提供可执行代码，也不授予执行资格。
type Registry interface {
	// List 返回工作空间登记的 ID。
	List(context.Context, string) ([]string, error)
	// Exists 检查一个 ID 是否已登记。
	Exists(context.Context, string, string) (bool, error)
}

// Registration 将固定声明与实现绑定；启动后不替换。
type Registration struct {
	// Definition 是当前发布的业务契约。
	Definition TaskDefinition
	// Implementation 执行该定义的输入和查询。
	Implementation TaskExecutor
}

// TaskCatalog 只管理代码注册和工作台登记。
type TaskCatalog struct {
	tasks    map[string]Registration
	ids      []string
	registry Registry
}

// taskIdentifier 约束可放进路由及安全日志的标识。
var taskIdentifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$`)

// NewTaskCatalog 校验发布声明，并按 ID 将其与实现绑定。
func NewTaskCatalog(registry Registry, tasks ...Registration) (*TaskCatalog, error) {
	definitions := make([]TaskDefinition, 0, len(tasks))
	for _, task := range tasks {
		if task.Implementation == nil {
			return nil, fmt.Errorf("算子缺少执行实现：%s", task.Definition.ID)
		}
		definitions = append(definitions, task.Definition)
	}
	ids, err := PublishedIDs(definitions)
	if err != nil {
		return nil, err
	}
	catalog := &TaskCatalog{tasks: make(map[string]Registration, len(tasks)), ids: ids, registry: registry}
	for _, task := range tasks {
		catalog.tasks[task.Definition.ID] = task
	}
	return catalog, nil
}

// PublishedIDs 校验发布声明并返回有序 ID；迁移调用时不需要执行实例。
func PublishedIDs(definitions []TaskDefinition) ([]string, error) {
	ids := make([]string, 0, len(definitions))
	seen := make(map[string]struct{}, len(definitions))
	for _, definition := range definitions {
		if !taskIdentifier.MatchString(definition.ID) || definition.Name == "" {
			return nil, fmt.Errorf("算子缺少有效 ID 或名称")
		}
		if _, exists := seen[definition.ID]; exists {
			return nil, fmt.Errorf("算子 ID 重复：%s", definition.ID)
		}
		if !json.Valid(definition.Example) || !json.Valid(definition.ExampleOutput) {
			return nil, fmt.Errorf("算子示例不是有效 JSON：%s", definition.ID)
		}
		if definition.Dependency.RequiresModelConnection && definition.ExternalData == "" {
			return nil, fmt.Errorf("模型算子缺少外发说明：%s", definition.ID)
		}
		seen[definition.ID] = struct{}{}
		ids = append(ids, definition.ID)
	}
	sort.Strings(ids)
	return ids, nil
}

// CheckPublished 在启动时只读核对每个实现已有登记，不在网关补写数据。
func (c *TaskCatalog) CheckPublished(ctx context.Context) error {
	for _, id := range c.ids {
		if _, err := c.Lookup(ctx, domain.WorkspaceID, id); err != nil {
			return fmt.Errorf("核对算子 %s：请运行 make migrate：%w", id, err)
		}
	}
	return nil
}

// Lookup 要求工作台登记和本进程的实现同时存在。
func (c *TaskCatalog) Lookup(ctx context.Context, workspace, id string) (Registration, error) {
	task, found := c.tasks[id]
	if found && workspace == domain.WorkspaceID {
		exists, err := c.registry.Exists(ctx, workspace, id)
		if err != nil {
			return Registration{}, err
		}
		if exists {
			return task, nil
		}
	}
	return Registration{}, domain.Problem("NOT_FOUND", "operator_id", "未找到算子")
}

// ListTasks 返回卡片所需的字段，模型配置不会影响列表。
func (c *TaskCatalog) ListTasks(ctx context.Context, workspace, query, category string) ([]TaskSummary, error) {
	ids, err := c.registry.List(ctx, workspace)
	if err != nil {
		return nil, err
	}
	sort.Strings(ids)
	term := strings.ToLower(strings.TrimSpace(query))
	items := make([]TaskSummary, 0, len(ids))
	for _, id := range ids {
		task, found := c.tasks[id]
		item := task.Definition.TaskSummary
		if !found || (category != "" && item.Category != category) {
			continue
		}
		if strings.Contains(strings.ToLower(item.ID+" "+item.Name+" "+item.Description), term) {
			items = append(items, item)
		}
	}
	return items, nil
}

// Describe 返回已登记算子的代码定义。
func (c *TaskCatalog) Describe(ctx context.Context, workspace, id string) (TaskDefinition, error) {
	task, err := c.Lookup(ctx, workspace, id)
	return task.Definition, err
}

// ValidIdentifier 检查用于目录、回执或上游查询的安全编号。
func ValidIdentifier(id string) bool {
	return taskIdentifier.MatchString(id)
}
