// 本文件处理业务目录和画布节点目录的授权、分页及响应。
package handler

import (
	"context"
	"encoding/base64"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// OperatorHandler 输出共享目录，不接触私有运行配置。
type OperatorHandler struct {
	catalog *operator.Catalog
}

// NewOperatorHandler 注入业务目录和画布节点查询。
func NewOperatorHandler(catalog *operator.Catalog) *OperatorHandler {
	return &OperatorHandler{catalog: catalog}
}

// operatorPage 描述按算子 ID 排列的一页公开版本。
type operatorPage struct {
	Items []operator.Version `json:"items"`
	Next  string             `json:"next_cursor,omitempty"`
}

// List 列出每个已登记业务算子的最新版本。
func (h *OperatorHandler) List(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, h.catalog.DirectoryList, false)
}

// Canvas 列出内置节点及工作空间的全部登记版本。
func (h *OperatorHandler) Canvas(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, h.catalog.WorkflowNodes, true)
}

// operatorList 按查询词和分类读取已排序的目录。
type operatorList func(ctx context.Context, query, category string) ([]operator.Version, error)

// list 在查询和分页前验证当前调用方的目录权限。
func (h *OperatorHandler) list(w http.ResponseWriter, r *http.Request, load operatorList, allVersions bool) {
	if _, err := authz.Require(r.Context(), authz.ReadOperator); err != nil {
		Error(w, err)
		return
	}
	query := r.URL.Query()
	limit := 20
	if query.Has("limit") {
		value, err := strconv.Atoi(query.Get("limit"))
		if err != nil || value < 1 || value > 100 {
			Error(w, domain.Problem("INVALID_INPUT", "limit", "每页数量必须为 1 到 100"))
			return
		}
		limit = value
	}
	items, err := load(r.Context(), query.Get("q"), query.Get("category"))
	if err != nil {
		Error(w, err)
		return
	}
	cursor := query.Get("cursor")
	if allVersions && cursor != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || strings.Count(string(decoded), "\x00") != 1 {
			Error(w, domain.Problem("INVALID_INPUT", "cursor", "画布目录游标无效"))
			return
		}
		cursor = string(decoded)
	}
	start := sort.Search(len(items), func(index int) bool {
		return operatorCursorKey(items[index], allVersions) > cursor
	})
	page := operatorPage{Items: items[start:]}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		page.Next = operatorCursorKey(page.Items[limit-1], allVersions)
		if allVersions {
			page.Next = base64.RawURLEncoding.EncodeToString([]byte(page.Next))
		}
	}
	Respond(w, http.StatusOK, page)
}

// operatorCursorKey 保留客户游标格式，画布额外用版本区分同标识的条目。
func operatorCursorKey(item operator.Version, allVersions bool) string {
	if allVersions {
		return item.ID + "\x00" + item.Version
	}
	return item.ID
}

// Version 只读取已登记的指定业务版本，客户和控制台各自先完成认证。
func (h *OperatorHandler) Version(w http.ResponseWriter, r *http.Request) {
	if _, err := authz.Require(r.Context(), authz.ReadOperator); err != nil {
		Error(w, err)
		return
	}
	version, err := h.catalog.DirectoryVersion(r.Context(), r.PathValue("operator_id"), r.PathValue("operator_version"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, version)
}
