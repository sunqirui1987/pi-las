// 本文件处理训练数据接入请求，区分成员回执与训练机只读授权，不暴露训练执行能力。
package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/training"
)

// TrainingHandler 连接控制台和训练数据服务。
type TrainingHandler struct {
	service  *training.TrainingService
	receipts Receipts
}

// NewTrainingHandler 显式注入训练服务和回执事务。
func NewTrainingHandler(service *training.TrainingService, receipts Receipts) *TrainingHandler {
	return &TrainingHandler{service: service, receipts: receipts}
}

// Preview 仅读取当前输入，不保存计划或占用训练资源。
func (h *TrainingHandler) Preview(w http.ResponseWriter, r *http.Request) {
	var request training.Request
	if err := ReadFormLimit(w, r, &request, 2<<20); err != nil {
		Error(w, err)
		return
	}
	prepared, err := h.service.Prepare(r.Context(), request)
	respondResult(w, http.StatusOK, prepared.Plan, err)
}

// Create 在外部核验后通过回执事务冻结个人数据计划。
func (h *TrainingHandler) Create(w http.ResponseWriter, r *http.Request) {
	var request training.Request
	if err := ReadFormLimit(w, r, &request, 2<<20); err != nil {
		Error(w, err)
		return
	}
	var prepared training.Prepared
	prepare := func(ctx context.Context) error {
		var err error
		prepared, err = h.service.PreparePublication(ctx, request)
		return err
	}
	commit := func(ctx context.Context) (training.Plan, error) {
		return h.service.Commit(ctx, request, prepared)
	}
	body := writeOncePrepared(w, r, h.receipts, "training.plan", "", http.StatusCreated, request, prepare, commit)
	if body != nil {
		var receipt struct {
			ID string `json:"plan_id"`
		}
		logger := logging.FromContext(r.Context())
		if err := json.Unmarshal(body, &receipt); err != nil {
			logger.WarnContext(r.Context(), "training.receipt_decode_failed")
			return
		}
		logger.InfoContext(r.Context(), "training.plan_receipt", "plan_id", receipt.ID, "datasets", len(request.IDs))
	}
}

// List 列出最近的个人接入记录，或按编号读取单个清单。
func (h *TrainingHandler) List(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("plan_id")
	plans, err := h.service.Plans(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	if id != "" {
		Respond(w, http.StatusOK, plans[0])
		return
	}
	Respond(w, http.StatusOK, plans)
}

// Delete 通过回执事务删除发布。并发同键重试不会影响其他发布。
func (h *TrainingHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("plan_id")
	commit := func(ctx context.Context) (bool, error) {
		return true, h.service.Delete(ctx, id)
	}
	if writeOncePrepared(w, r, h.receipts, "training.delete", id, 200, nil, nil, commit) != nil {
		logging.FromContext(r.Context()).InfoContext(r.Context(), "training.delete_receipt", "plan_id", id)
	}
}

// Bind 只接收公开编号，禁止缺失字段被解释为解除关联。
func (h *TrainingHandler) Bind(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("plan_id")
	var request struct {
		KeyID *string `json:"api_key_id"`
	}
	if err := ReadFormLimit(w, r, &request, 256); err != nil {
		Error(w, err)
		return
	}
	if request.KeyID == nil {
		Error(w, domain.Problem("INVALID_INPUT", "api_key_id", "请选择 API Key"))
		return
	}
	commit := func(ctx context.Context) (bool, error) {
		return true, h.service.Bind(ctx, id, *request.KeyID)
	}
	if writeOncePrepared(w, r, h.receipts, "training.key", id, 200, request, nil, commit) != nil {
		logging.FromContext(r.Context()).InfoContext(r.Context(), "training.key_receipt", "plan_id", id)
	}
}

// Read 对每个固定分片给出内容摘要，支持 Range 和 If-Range 续传。
func (h *TrainingHandler) Read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/octet-stream")
	send := func(body []byte) {
		digest := fmt.Sprintf("%x", sha256.Sum256(body))
		w.Header().Set("ETag", `"`+digest+`"`)
		w.Header().Set("X-Content-SHA256", digest)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	}
	err := h.service.Read(r.Context(), r.PathValue("plan_id"), r.PathValue("alias"), r.PathValue("part"), send)
	if err != nil {
		w.Header().Del("Content-Type")
		Error(w, err)
	}
}
