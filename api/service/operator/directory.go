// 本文件区分广场业务目录与工作流可使用的节点。
package operator

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// DirectoryRepository 读取已登记的公开声明，不接触申请表和私有调用字段。
type DirectoryRepository interface {
	// ProjectVersions 返回指定范围的公开声明；未请求全部版本时每个算子只返回最新版本。
	ProjectVersions(context.Context, string, bool) ([]Version, error)
	// LookupVersion 按指定范围、算子标识和版本读取公开声明，不返回私有配置。
	LookupVersion(context.Context, string, string, string) (Version, error)
}

// NewCatalog 装配内置流程节点和共享业务目录，内置标识保留给系统。
func NewCatalog(repository DirectoryRepository) *Catalog {
	catalog := Builtins()
	catalog.repository = repository
	return catalog
}

// Resolve 为图校验解析固定版本，允许使用内置节点。
func (c *Catalog) Resolve(ctx context.Context, id, version string) (Version, error) {
	if _, reserved := c.versions[id]; reserved {
		return c.Get(id, version)
	}
	return c.DirectoryVersion(ctx, id, version)
}

// DirectoryVersion 为广场和客户 API 精确查找已登记的业务算子，不公开内置节点。
func (c *Catalog) DirectoryVersion(ctx context.Context, id, version string) (Version, error) {
	identity, ok := auth.FromContext(ctx)
	_, reserved := c.versions[id]
	if reserved || !ok || identity.ProjectID != domain.WorkspaceID || c.repository == nil {
		return Version{}, domain.Problem("NOT_FOUND", "operator_id", "算子版本不存在")
	}
	return c.repository.LookupVersion(ctx, identity.ProjectID, id, version)
}

// DirectoryList 为广场和客户列表返回每个已登记算子的最新版本。
func (c *Catalog) DirectoryList(ctx context.Context, query, category string) ([]Version, error) {
	items, err := c.listRegistered(ctx, query, category, false)
	if err != nil {
		return nil, err
	}
	sortVersions(items)
	return items, nil
}

// WorkflowNodes 为画布和助手列出内置节点及全部已登记业务版本。
func (c *Catalog) WorkflowNodes(ctx context.Context, query, category string) ([]Version, error) {
	items, err := c.listRegistered(ctx, query, category, true)
	if err != nil {
		return nil, err
	}
	items = append(items, c.List(query, category)...)
	sortVersions(items)
	return items, nil
}

// sortVersions 使目录顺序与分页游标的字节比较一致，不依赖数据库排序规则。
func sortVersions(items []Version) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].ID != items[j].ID {
			return items[i].ID < items[j].ID
		}
		return items[i].Version < items[j].Version
	})
}

// listRegistered 限定工作空间范围，并保留系统节点标识供流程使用。
func (c *Catalog) listRegistered(ctx context.Context, query, category string, allVersions bool) ([]Version, error) {
	items := []Version{}
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.ProjectID != domain.WorkspaceID || c.repository == nil {
		return items, nil
	}
	entries, err := c.repository.ProjectVersions(ctx, identity.ProjectID, allVersions)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if _, reserved := c.versions[entry.ID]; !reserved && matches(entry, query, category) {
			items = append(items, entry)
		}
	}
	return items, nil
}

// matches 判断公开分类和名称是否符合筛选。
func matches(version Version, query, category string) bool {
	return (category == "" || category == version.Category) &&
		strings.Contains(strings.ToLower(version.ID+version.Name), strings.ToLower(query))
}

// VersionMissing 将未知版本与真实的目录故障区分开。
func VersionMissing(err error) bool {
	var problem *domain.Error
	return errors.As(err, &problem) && problem.Code == "NOT_FOUND"
}
