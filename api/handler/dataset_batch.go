// 本文件只处理控制台批次受理、按发起人查询和失败分区恢复。
package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/datasetbatch"
)

// BatchHandler 将成员操作绑定到受理回执。
type BatchHandler struct {
	service  *datasetbatch.Service
	receipts Receipts
}

// NewBatchHandler 复用网关的回执仓储。
func NewBatchHandler(service *datasetbatch.Service, receipts Receipts) *BatchHandler {
	return &BatchHandler{service: service, receipts: receipts}
}

// Create 只提交扫描意图，不在请求中读取对象。
func (h *BatchHandler) Create(w http.ResponseWriter, r *http.Request) {
	var input datasetbatch.Request
	if err := ReadFormLimit(w, r, &input, 8192); err != nil {
		Error(w, err)
		return
	}
	validate := func(ctx context.Context) error {
		return h.service.ValidatePlan(ctx, input)
	}
	writeOncePrepared(w, r, h.receipts, "dataset.batch", "", http.StatusAccepted, input, validate, func(ctx context.Context) (datasetbatch.Summary, error) {
		return h.service.Create(ctx, input)
	})
}

// List 返回本人最近的批次。
func (h *BatchHandler) List(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.List(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, items)
}

// Page 按分区位置分页，禁止客户端指定工作台或发起人。
func (h *BatchHandler) Page(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	for key := range query {
		if (key != "after" && key != "failed") || len(query[key]) != 1 {
			Error(w, domain.Problem("INVALID_INPUT", "query", "分区筛选参数无效"))
			return
		}
	}
	if query.Has("failed") && query.Get("failed") != "1" {
		Error(w, domain.Problem("INVALID_INPUT", "failed", "失败分区筛选无效"))
		return
	}
	var after int64
	if value := r.URL.Query().Get("after"); value != "" {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 0 {
			Error(w, domain.Problem("INVALID_INPUT", "after", "分区游标无效"))
			return
		}
		after = n
	}
	page, err := h.service.Page(r.Context(), r.PathValue("batch_id"), after, query.Has("failed"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, page)
}

// Retry 要求明确位置，零号代表目录扫描。
func (h *BatchHandler) Retry(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Position *int64 `json:"position"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	if input.Position == nil || *input.Position < 0 {
		Error(w, domain.Problem("INVALID_INPUT", "position", "请选择失败分区"))
		return
	}
	id := r.PathValue("batch_id")
	writeOnce(w, r, h.receipts, "dataset.batch_retry", id, http.StatusAccepted, input, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, h.service.Retry(ctx, id, *input.Position)
	})
}
