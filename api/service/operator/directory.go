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

// Resolve 为图校验解析固定版本，允许使用内置节点。
func (c *Catalog) Resolve(ctx context.Context, id, version string) (Version, error) {
	if _, reserved := c.versions[id]; reserved {
		return c.Get(id, version)
	}
	return c.DirectoryVersion(ctx, id, version)
}

// DirectoryVersion 为广场和客户 API 精确查找代码业务算子，不公开内置节点。
func (c *Catalog) DirectoryVersion(ctx context.Context, id, version string) (Version, error) {
	identity, _ := auth.FromContext(ctx)
	found, err := c.registration(identity.WorkspaceID, id, version)
	if err != nil {
		return Version{}, err
	}
	declaration, _, err := c.state(ctx, identity.WorkspaceID, found.definition)
	return declaration, err
}

// DirectoryList 为广场和客户列表返回代码声明的业务算子。
func (c *Catalog) DirectoryList(ctx context.Context, query, category string) ([]Version, error) {
	items, err := c.listRegistered(ctx, query, category, false)
	if err != nil {
		return nil, err
	}
	sortVersions(items)
	return items, nil
}

// WorkflowNodes 为画布列出内置节点及代码业务版本。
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

// listRegistered 限定工作台范围；广场按发布顺序为每个算子选一个版本。
func (c *Catalog) listRegistered(ctx context.Context, query, category string, allVersions bool) ([]Version, error) {
	items := []Version{}
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.WorkspaceID != domain.WorkspaceID {
		return items, nil
	}
	for key, found := range c.registered {
		if !allVersions && c.latest[key.id] != key.version {
			continue
		}
		if !matches(found.definition.Public, query, category) {
			continue
		}
		declaration, _, err := c.state(ctx, identity.WorkspaceID, found.definition)
		if err != nil {
			return nil, err
		}
		items = append(items, declaration)
	}
	return items, nil
}

// state 复制公开声明并按精确版本和当前依赖修订投影可用性。
func (c *Catalog) state(ctx context.Context, workspace string, definition Definition) (Version, string, error) {
	declaration := definition.Public
	revision, available, err := c.verification.State(ctx, workspace, declaration.ID, declaration.Version, definition.Dependency)
	if err != nil {
		return Version{}, "", err
	}
	if available {
		declaration.Availability = "AVAILABLE"
	}
	return declaration, revision, nil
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
