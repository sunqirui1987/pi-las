// 本文件只在控制台注册工作流和节点库，不复用客户算子路由。
package router

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/handler"
)

const (
	consoleWorkflowList = "GET /internal/workflows"
	consoleWorkflowRun  = "GET /internal/workflows/{workflow_id}/runs/{run_id}"
)

// registerWorkflows 对读写操作均使用工作台身份与同源约束。
func registerWorkflows(mux *http.ServeMux, h *handler.WorkflowHandler, protected func(http.HandlerFunc) http.Handler) {
	mux.Handle(consoleWorkflowList, protected(h.ListWorkflow))
	mux.Handle("POST /internal/workflows", protected(h.SaveWorkflow))
	mux.Handle("GET /internal/workflows/{workflow_id}", protected(h.GetWorkflow))
	mux.Handle("PUT /internal/workflows/{workflow_id}", protected(h.SaveWorkflow))
	mux.Handle("DELETE /internal/workflows/{workflow_id}", protected(h.DeleteWorkflow))
	mux.Handle("GET /internal/workflows/{workflow_id}/runs", protected(h.ListRuns))
	mux.Handle(consoleWorkflowRun, protected(h.GetRun))
	mux.Handle("POST /internal/workflows/{workflow_id}/runs", protected(h.SubmitRun))
	mux.Handle("GET /internal/work-nodes", protected(h.ListNode))
	mux.Handle("POST /internal/work-nodes", protected(h.SaveNode))
	mux.Handle("GET /internal/work-nodes/{node_id}", protected(h.GetNode))
	mux.Handle("PUT /internal/work-nodes/{node_id}", protected(h.SaveNode))
}
