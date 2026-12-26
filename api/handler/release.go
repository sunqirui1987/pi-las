// 本文件只处理控制台交付状态、冻结和下载的传输协议。
package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// ReleaseHandler 复用工作台的幂等回执。
type ReleaseHandler struct {
	service  *dataset.ReleaseService
	receipts Receipts
}

// NewReleaseHandler 注入交付服务和原子回执。
func NewReleaseHandler(service *dataset.ReleaseService, receipts Receipts) *ReleaseHandler {
	return &ReleaseHandler{service: service, receipts: receipts}
}

// Status 查询本人数据集的最新提交阶段。
func (h *ReleaseHandler) Status(w http.ResponseWriter, r *http.Request) {
	view, err := h.service.Status(r.Context(), r.PathValue("dataset_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, view)
}

// Decide 在回执事务中确认模型外发或完整的人工复核表。
func (h *ReleaseHandler) Decide(w http.ResponseWriter, r *http.Request) {
	var input dataset.ReviewForm
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("dataset_id")
	commit := func(ctx context.Context) (datasetRegistered, error) {
		return datasetRegistered{ID: id}, h.service.Decide(ctx, id, input)
	}
	writeOnce(w, r, h.receipts, authz.RegisterDataset, "dataset.review", id, http.StatusAccepted, input, commit)
}

// Freeze 使用页面确认的摘要约束一次性发布。
func (h *ReleaseHandler) Freeze(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Digest string `json:"sha256"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("dataset_id")
	commit := func(ctx context.Context) (datasetRegistered, error) {
		return datasetRegistered{ID: id}, h.service.Freeze(ctx, id, input.Digest)
	}
	writeOnce(w, r, h.receipts, authz.RegisterDataset, "dataset.freeze", id, http.StatusOK, input, commit)
}

// Download 不将对象地址、原始文件或签名转发给浏览器。
func (h *ReleaseHandler) Download(w http.ResponseWriter, r *http.Request) {
	body, err := h.service.Download(r.Context(), r.PathValue("dataset_id"))
	if err != nil {
		Error(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", "attachment; filename=lerobot-v3-v1.tar")
	if _, err := w.Write(body); err != nil {
		slog.Warn("交付包下载中断")
	}
}
