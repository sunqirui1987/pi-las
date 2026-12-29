// 本文件只在控制台处理结果校对和交付，保留业务范围与幂等回执。
package handler

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// Review 事务外读取原录制，提交时同一事务保存新登记和回执。
func (h *DatasetHandler) Review(w http.ResponseWriter, r *http.Request) {
	var input dataset.Review
	if err := ReadFormLimit(w, r, &input, 4<<20); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("dataset_id")
	var prepared dataset.PreparedReview
	check := func(ctx context.Context) error {
		var err error
		prepared, err = h.service.PrepareReview(ctx, id, input)
		return err
	}
	commit := func(ctx context.Context) (datasetRegistered, error) {
		saved, err := h.service.CommitReview(ctx, prepared)
		return datasetRegistered{ID: saved}, err
	}
	body := writeOncePrepared(w, r, h.receipts, "dataset.review", id, http.StatusCreated, input, check, commit)
	if body != nil {
		logging.FromContext(r.Context()).InfoContext(r.Context(), "dataset.review_receipt", "dataset_id", id, "changes", len(input.Changes))
	}
}

// Targets 列出授权结果根，凭证永不离开服务端。
func (h *DatasetHandler) Targets(w http.ResponseWriter, r *http.Request) {
	locations, err := h.service.Targets(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, datasetLocations{Items: locations})
}

// Export 将结果交付到按版本唯一的七牛位置，重复请求核验相同内容。
func (h *DatasetHandler) Export(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ConnectionID string `json:"connection_id"`
	}
	if err := ReadFormLimit(w, r, &input, 1024); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("dataset_id")
	result, err := h.service.Export(r.Context(), id, input.ConnectionID)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, result)
}

// Quality 按共享目录权限返回结果覆盖概览。
func (h *DatasetHandler) Quality(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.Quality(r.Context(), r.PathValue("dataset_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, result)
}
