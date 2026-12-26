// 本文件处理模型测试的 HTTP 表单、回执和安全结果投影。
package handler

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
)

// ModelTestHandler 处理管理员模型测试，客户 API 不开放此入口。
type ModelTestHandler struct {
	service  *modeltest.Service
	receipts Receipts
}

// NewModelTestHandler 装配持久化受理和查询，不启动调度。
func NewModelTestHandler(service *modeltest.Service, receipts Receipts) *ModelTestHandler {
	return &ModelTestHandler{service: service, receipts: receipts}
}

// Detail 查询管理员可见的精确登记版本。
func (h *ModelTestHandler) Detail(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.Detail(r.Context(), r.PathValue("operator_id"), r.PathValue("operator_version"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, result)
}

// Sources 列出已登记的可读数据和已发布的隔离结果。
func (h *ModelTestHandler) Sources(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Sources(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, struct {
		Items []dataset.TestSource `json:"items"`
	}{Items: items})
}

// Preview 返回测试数据集的 Episode 和相机摘要。
func (h *ModelTestHandler) Preview(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.Preview(r.Context(), r.PathValue("dataset_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, result)
}

// SubmitDataset 在回执事务外验证输入，在同一事务内受理测试和幂等回执。
func (h *ModelTestHandler) SubmitDataset(w http.ResponseWriter, r *http.Request) {
	identity, err := modeltest.Identity(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	var input modeltest.DatasetInput
	if err := ReadFormLimit(w, r, &input, 2048); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("operator_id")
	version := r.PathValue("operator_version")
	var prepared modeltest.PreparedInput
	prepare := func(ctx context.Context) error {
		var err error
		prepared, err = h.service.Prepare(ctx, id, version, input)
		return err
	}
	writeForIdentity(w, r, h.receipts, identity, "operator.model_test_dataset", id, http.StatusAccepted, []any{version, input}, prepare, func(ctx context.Context) (modeltest.View, error) {
		return h.service.SubmitDataset(ctx, id, version, input, prepared)
	})
}

// Get 只展示原调用者的精确版本测试结果。
func (h *ModelTestHandler) Get(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.Get(r.Context(), r.PathValue("operator_id"), r.PathValue("operator_version"), r.PathValue("test_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, result)
}
