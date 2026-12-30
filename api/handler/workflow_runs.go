// 本文件受理控制台运行并读取原发起人的进度。
package handler

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// SubmitRun 使用原点、身份和幂等回执保护工作流受理。
func (h *WorkflowHandler) SubmitRun(w http.ResponseWriter, r *http.Request) {
	var input workflow.RunRequest
	if err := ReadFormLimit(w, r, &input, 4096); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("workflow_id")
	requestID := w.Header().Get(RequestIDHeader)
	var prepared workflow.PreparedRun
	saved := writeOncePrepared(w, r, h.receipts, "workflow.run", id, http.StatusAccepted, input,
		func(ctx context.Context) error {
			var err error
			prepared, err = h.runs.Prepare(ctx, id, input)
			return err
		}, func(ctx context.Context) (workflow.RunView, error) {
			return h.runs.Submit(ctx, prepared, requestID)
		})
	if saved != nil {
		var receipt workflow.RunView
		if err := json.Unmarshal(saved, &receipt); err == nil {
			logging.FromContext(r.Context()).InfoContext(r.Context(), "workflow.submit_receipt", "workflow_id", id,
				"run_id", receipt.ID, "workflow_version", receipt.Version, "mode", receipt.Mode, "target_node_id", receipt.TargetNodeID)
		}
	}
}

// ListRuns 不向流程维护者或管理员公开其他成员的运行。
func (h *WorkflowHandler) ListRuns(w http.ResponseWriter, r *http.Request) {
	list, err := h.runs.List(r.Context(), r.PathValue("workflow_id"))
	respondResult(w, http.StatusOK, workflowItems[workflow.RunView]{Items: list}, err)
}

// GetRun 读取数据库中已有的检查点和结果引用。
func (h *WorkflowHandler) GetRun(w http.ResponseWriter, r *http.Request) {
	item, err := h.runs.Get(r.Context(), r.PathValue("workflow_id"), r.PathValue("run_id"))
	respondResult(w, http.StatusOK, item, err)
}

// Preflight 仅返回当前成员的安全估算，不进入幂等写入路径。
func (h *WorkflowHandler) Preflight(w http.ResponseWriter, r *http.Request) {
	var input workflow.RunRequest
	if err := ReadFormLimit(w, r, &input, 4096); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("workflow_id")
	result, err := h.runs.Preflight(r.Context(), id, input)
	if err == nil {
		logging.FromContext(r.Context()).InfoContext(r.Context(), "workflow.preflight", "workflow_id", id, "runnable", result.Runnable, "issue_count", len(result.Issues))
	}
	w.Header().Set("Cache-Control", "no-store")
	respondResult(w, http.StatusOK, result, err)
}
