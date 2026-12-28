// 本文件受理控制台运行并读取原发起人的进度。
package handler

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// ExecutionEnabled 决定网关是否注册受理入口；关停受理时仍可读取回执。
func (h *WorkflowHandler) ExecutionEnabled() bool {
	return h.enabled
}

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
	saved := writeOncePrepared(w, r, h.receipts, authz.ManageWorkflow, "workflow.run", id, http.StatusAccepted, input,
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
				"run_id", receipt.ID, "workflow_version", receipt.Version)
		}
	}
}

// ListRuns 不向流程维护者或管理员公开其他成员的运行。
func (h *WorkflowHandler) ListRuns(w http.ResponseWriter, r *http.Request) {
	list, err := h.runs.List(r.Context(), r.PathValue("workflow_id"))
	respondWorkflow(w, http.StatusOK, workflowItems[workflow.RunView]{Items: list}, err)
}

// GetRun 读取数据库中已有的检查点和结果引用。
func (h *WorkflowHandler) GetRun(w http.ResponseWriter, r *http.Request) {
	item, err := h.runs.Get(r.Context(), r.PathValue("workflow_id"), r.PathValue("run_id"))
	respondWorkflow(w, http.StatusOK, item, err)
}
