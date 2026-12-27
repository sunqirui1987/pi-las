package handler

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/authz"
)

// workflowSettings 只承载名称，禁止配置请求提交图或修订。
type workflowSettings struct {
	Name string `json:"name"`
}

// Rename 以工作台内的工作流 ID 更新名称，同一请求可安全重试。
func (h *WorkflowHandler) Rename(w http.ResponseWriter, r *http.Request) {
	var input workflowSettings
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("workflow_id")
	writeOnce(w, r, h.receipts, authz.EditWorkflow, "workflow.rename", id, http.StatusOK, input, func(ctx context.Context) (workflowSettings, error) {
		name, err := h.service.Rename(ctx, id, input.Name)
		return workflowSettings{Name: name}, err
	})
}

// Delete 只删除控制台指定的工作流，重试时返回已提交的删除回执。
func (h *WorkflowHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("workflow_id")
	writeOnce(w, r, h.receipts, authz.EditWorkflow, "workflow.delete", id, http.StatusOK, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, h.service.Delete(ctx, id)
	})
}
