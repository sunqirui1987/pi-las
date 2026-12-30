// 本文件提供任务中心的本人列表与清理入口。
package handler

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/taskcenter"
)

// TaskCenterHandler 将列表请求交给任务中心服务。
type TaskCenterHandler struct {
	tasks    *taskcenter.Service
	receipts Receipts
}

// NewTaskCenterHandler 注入任务中心服务和共用的幂等回执。
func NewTaskCenterHandler(tasks *taskcenter.Service, receipts Receipts) *TaskCenterHandler {
	return &TaskCenterHandler{tasks: tasks, receipts: receipts}
}

// List 返回当前登录账号的分页摘要。
func (h *TaskCenterHandler) List(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, err := h.tasks.List(r.Context(), query.Get("cursor"), query.Get("group"), query.Get("query"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, page)
}

// Hide 复用控制台幂等事务，响应中只返回批次编号和数量。
func (h *TaskCenterHandler) Hide(w http.ResponseWriter, r *http.Request) {
	var input taskcenter.HideRequest
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	commit := func(ctx context.Context) (taskcenter.Batch, error) {
		return h.tasks.Hide(ctx, input)
	}
	body := writeOncePrepared(w, r, h.receipts, "task_center.hide", "", http.StatusOK, input, nil, commit)
	if body != nil {
		logging.FromContext(r.Context()).InfoContext(r.Context(), "task_center.hide_receipt", "count", input.Count)
	}
}

// Restore 恢复原批次，重放不会对后来再次清理的任务产生影响。
func (h *TaskCenterHandler) Restore(w http.ResponseWriter, r *http.Request) {
	var input taskcenter.Batch
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	commit := func(ctx context.Context) (taskcenter.Batch, error) {
		return h.tasks.Restore(ctx, input)
	}
	body := writeOncePrepared(w, r, h.receipts, "task_center.restore", "", http.StatusOK, input, nil, commit)
	if body != nil {
		logging.FromContext(r.Context()).InfoContext(r.Context(), "task_center.restore_receipt", "count", input.Count)
	}
}
