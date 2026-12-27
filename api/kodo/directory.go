// 本文件在获准前缀内按层列举 Kodo 虚拟目录，不读取对象正文。
package kodo

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// DirectoryPage 只暴露当前层子目录和用于翻页的游标。
type DirectoryPage struct {
	Prefixes []string `json:"prefixes"`
	Marker   string   `json:"marker,omitempty"`
}

// ListDirectories 使用七牛的分隔符列举，拒绝越界响应及无效游标。
func (c *Client) ListDirectories(ctx context.Context, workspaceID string, location Location, marker string) (DirectoryPage, error) {
	if !validDirectoryMarker(marker) {
		return DirectoryPage{}, domain.Problem("INVALID_INPUT", "marker", "目录翻页游标无效")
	}
	grant, err := c.connection(ctx, workspaceID, location)
	if err != nil {
		return DirectoryPage{}, err
	}
	query := url.Values{"bucket": {location.Bucket}, "prefix": {location.Prefix}, "marker": {marker}, "limit": {"100"}, "delimiter": {"/"}}
	var response struct {
		Prefixes []string `json:"commonPrefixes"`
		Marker   string   `json:"marker"`
	}
	if err := c.manage(ctx, grant, grant.ListOrigin, "列出目录", "/list?"+query.Encode(), &response); err != nil {
		return DirectoryPage{}, err
	}
	if !validDirectoryMarker(response.Marker) || (response.Marker != "" && response.Marker == marker) || len(response.Prefixes) > 100 {
		return DirectoryPage{}, storageReadError("校验目录列表", 0)
	}
	page := DirectoryPage{Prefixes: []string{}, Marker: response.Marker}
	seen := make(map[string]bool)
	for _, prefix := range response.Prefixes {
		relative, within := strings.CutPrefix(prefix, location.Prefix)
		child := strings.TrimSuffix(relative, "/")
		if !within || !strings.HasSuffix(relative, "/") || strings.Contains(child, "/") {
			return DirectoryPage{}, storageReadError("校验目录列表", 0)
		}
		// 七牛允许不规范的对象键，但这些键不能作为目录选择。
		loc := location
		loc.Prefix = prefix
		if loc.Valid() && !seen[prefix] {
			page.Prefixes = append(page.Prefixes, prefix)
			seen[prefix] = true
		}
	}
	sort.Strings(page.Prefixes)
	return page, nil
}

// validDirectoryMarker 限制不透明游标的长度与控制字符，不解析七牛的内部格式。
func validDirectoryMarker(marker string) bool {
	return len(marker) <= 4096 && !strings.ContainsFunc(marker, unicode.IsControl)
}
