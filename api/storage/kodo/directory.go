// 本文件在获准前缀内按层列举 Kodo 虚拟目录，不读取对象正文。
package kodo

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// ListDirectories 使用七牛的分隔符列举，拒绝越界响应及无效游标。
func (c *Client) ListDirectories(ctx context.Context, workspaceID string, location storage.Location, marker string) (storage.DirectoryPage, error) {
	if !validDirectoryMarker(marker) {
		return storage.DirectoryPage{}, domain.Problem("INVALID_INPUT", "marker", "目录翻页游标无效")
	}
	grant, err := c.connection(ctx, workspaceID, location)
	if err != nil {
		return storage.DirectoryPage{}, err
	}
	query := url.Values{"bucket": {location.Bucket}, "prefix": {location.Prefix}, "marker": {marker}, "limit": {"100"}, "delimiter": {"/"}}
	var response struct {
		Prefixes []string `json:"commonPrefixes"`
		Marker   string   `json:"marker"`
	}
	if err := c.manage(ctx, grant, grant.ListOrigin, "列出目录", "list", "/list?"+query.Encode(), &response); err != nil {
		return storage.DirectoryPage{}, err
	}
	if !validDirectoryMarker(response.Marker) || (response.Marker != "" && response.Marker == marker) || len(response.Prefixes) > 100 {
		return storage.DirectoryPage{}, storageReadError(grant, "校验目录列表", "list", "invalid_pagination", http.StatusOK)
	}
	page := storage.DirectoryPage{Prefixes: []string{}, Marker: response.Marker}
	seen := make(map[string]bool)
	for _, prefix := range response.Prefixes {
		relative, within := strings.CutPrefix(prefix, location.Prefix)
		child := strings.TrimSuffix(relative, "/")
		if !within || !strings.HasSuffix(relative, "/") || strings.Contains(child, "/") {
			return storage.DirectoryPage{}, storageReadError(grant, "校验目录列表", "list", "out_of_scope_response", http.StatusOK)
		}
		if prefix == grant.Prefix+storage.TestMediaPrefix {
			continue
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
