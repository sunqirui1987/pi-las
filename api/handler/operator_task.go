// 本文件装配独立算子的统一 Submit / Poll，不处理数据集运行。
package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// OperatorTaskHandler 返回业务目录和使用原发起人授权的独立回执。
type OperatorTaskHandler struct {
	catalog  *operator.TaskCatalog
	tasks    *operatortask.TaskService
	receipts Receipts
}

// NewOperatorTaskHandler 注入算子目录、独立任务和受理幂等仓储。
func NewOperatorTaskHandler(catalog *operator.TaskCatalog, tasks *operatortask.TaskService, receipts Receipts) *OperatorTaskHandler {
	return &OperatorTaskHandler{catalog: catalog, tasks: tasks, receipts: receipts}
}

// List 返回工作空间内的公开算子摘要。
func (h *OperatorTaskHandler) List(w http.ResponseWriter, r *http.Request) {
	actor, err := authz.Require(r.Context(), authz.ReadOperator)
	if err != nil {
		Error(w, err)
		return
	}
	query := r.URL.Query()
	items, err := h.catalog.ListTasks(r.Context(), actor.WorkspaceID, query.Get("q"), query.Get("category"))
	if err != nil {
		Error(w, err)
		return
	}
	limit := 20
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			Error(w, domain.Problem("INVALID_INPUT", "limit", "每页数量必须为 1 到 100"))
			return
		}
	}
	cursor := query.Get("cursor")
	start := sort.Search(len(items), func(i int) bool { return items[i].ID > cursor })
	items = items[start:]
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[limit-1].ID
	}
	Respond(w, http.StatusOK, struct {
		Items []operator.TaskSummary `json:"items"`
		Next  string                 `json:"next_cursor,omitempty"`
	}{Items: items, Next: next})
}

// Detail 返回参数说明、示例和普通运行资格，不暴露私有依赖。
func (h *OperatorTaskHandler) Detail(w http.ResponseWriter, r *http.Request) {
	actor, err := authz.Require(r.Context(), authz.ReadOperator)
	if err != nil {
		Error(w, err)
		return
	}
	item, err := h.tasks.Describe(r.Context(), actor.WorkspaceID, r.PathValue("operator_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, item)
}

// Submit 为指定入口用途绑定唯一幂等范围并返回 202。
func (h *OperatorTaskHandler) Submit(purpose operatortask.Purpose) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, err := operatortask.AuthorizeTask(r.Context(), purpose)
		if err != nil {
			Error(w, err)
			return
		}
		var request operatortask.TaskSubmit
		if err := ReadFormLimit(w, r, &request, 544<<10); err != nil {
			Error(w, err)
			return
		}
		// 规范化业务 JSON 后计算幂等摘要，键顺序和空白不会产生虚假冲突。
		if len(request.Data) == 0 || len(request.Data) > operator.MaxTaskData {
			Error(w, domain.Problem("INVALID_INPUT", "data", "必须提供算子输入，大小不能超过 512 KiB"))
			return
		}
		var value any
		if err := decode(request.Data, &value); err != nil {
			Error(w, err)
			return
		}
		request.Data, err = json.Marshal(value)
		if err != nil {
			Error(w, err)
			return
		}
		if purpose != operatortask.TestTask && request.ConfirmExternal {
			Error(w, domain.Problem("INVALID_INPUT", "confirm_external", "仅资格验证使用外发确认字段"))
			return
		}
		requestID := w.Header().Get(RequestIDHeader)
		body := writeForIdentity(w, r, h.receipts, actor, "operator.submit."+string(purpose), "", http.StatusAccepted, request, nil,
			func(ctx context.Context) (operatortask.TaskReceipt, error) {
				return h.tasks.Submit(ctx, purpose, request, requestID)
			})
		if body != nil {
			var receipt operatortask.TaskReceipt
			if json.Unmarshal(body, &receipt) == nil {
				logging.FromContext(r.Context()).InfoContext(r.Context(), "operator.submit_receipt", "task_id", receipt.Metadata.ID)
			}
		}
	}
}

// Poll 为指定用途读取原发起人的终态或当前进度。
func (h *OperatorTaskHandler) Poll(purpose operatortask.Purpose) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request operatortask.TaskPoll
		if err := ReadForm(w, r, &request); err != nil {
			Error(w, err)
			return
		}
		item, err := h.tasks.Poll(r.Context(), purpose, request)
		if err != nil {
			Error(w, err)
			return
		}
		logging.FromContext(r.Context()).InfoContext(r.Context(), "operator.poll_receipt", "task_id", item.Metadata.ID, "task_status", item.Metadata.Status)
		Respond(w, http.StatusOK, item)
	}
}
