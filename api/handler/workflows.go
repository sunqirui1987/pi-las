// 本文件将工作流及工作节点的控制台请求映射到业务服务。
package handler

import (
	"net/http"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// WorkflowHandler 承接工作流定义、工作节点与运行请求。
type WorkflowHandler struct {
	flows    *workflow.Service
	nodes    *worknode.Service
	runs     *workflow.RunService
	receipts Receipts
}

// NewWorkflowHandler 注入现有业务服务，不管理数据库或后台任务。
func NewWorkflowHandler(flows *workflow.Service, nodes *worknode.Service, runs *workflow.RunService, receipts Receipts) *WorkflowHandler {
	return &WorkflowHandler{flows: flows, nodes: nodes, runs: runs, receipts: receipts}
}

// ListWorkflow 返回当前成员可见的工作流目录。
func (h *WorkflowHandler) ListWorkflow(w http.ResponseWriter, r *http.Request) {
	list, err := h.runs.Directory(r.Context())
	respondWorkflow(w, http.StatusOK, workflowItems[workflow.DirectoryItem]{Items: list}, err)
}

// GetWorkflow 读取共享工作流当前保存的定义。
func (h *WorkflowHandler) GetWorkflow(w http.ResponseWriter, r *http.Request) {
	item, err := h.flows.Get(r.Context(), r.PathValue("workflow_id"))
	respondWorkflow(w, http.StatusOK, item, err)
}

// SaveWorkflow 创建或保存工作流。
func (h *WorkflowHandler) SaveWorkflow(w http.ResponseWriter, r *http.Request) {
	var change workflow.Change
	if err := ReadFormLimit(w, r, &change, 128<<10); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("workflow_id")
	item, err := h.flows.Save(r.Context(), id, change)
	respondWorkflow(w, saveStatus(id), item, err)
}

// DeleteWorkflow 只删除有维护权限且未产生运行快照的工作流。
func (h *WorkflowHandler) DeleteWorkflow(w http.ResponseWriter, r *http.Request) {
	if err := h.flows.Delete(r.Context(), r.PathValue("workflow_id")); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListNode 返回可见工作节点和系统默认包装。
func (h *WorkflowHandler) ListNode(w http.ResponseWriter, r *http.Request) {
	list, err := h.nodes.List(r.Context())
	respondWorkflow(w, http.StatusOK, workflowItems[worknode.Summary]{Items: list}, err)
}

// GetNode 按精确版本读取可复用节点；草稿由节点服务隔离。
func (h *WorkflowHandler) GetNode(w http.ResponseWriter, r *http.Request) {
	version, err := requestedVersion(r)
	if err != nil {
		Error(w, err)
		return
	}
	item, err := h.nodes.Get(r.Context(), worknode.Ref{ID: r.PathValue("node_id"), Version: version})
	respondWorkflow(w, http.StatusOK, item, err)
}

// SaveNode 创建、保存或发布自定义工作节点。
func (h *WorkflowHandler) SaveNode(w http.ResponseWriter, r *http.Request) {
	var change worknode.Change
	if err := ReadFormLimit(w, r, &change, 64<<10); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("node_id")
	item, err := h.nodes.Save(r.Context(), id, change)
	respondWorkflow(w, saveStatus(id), item, err)
}

// workflowItems 是列表接口的稳定包络。
type workflowItems[T any] struct {
	Items []T `json:"items"`
}

// requestedVersion 将省略的版本映射为默认视图，拒绝无效编号。
func requestedVersion(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("version")
	if raw == "" {
		return 0, nil
	}
	version, err := strconv.Atoi(raw)
	if err != nil || version < 0 || version > 1<<30 {
		return 0, domain.Problem("INVALID_INPUT", "version", "请选择有效的版本")
	}
	return version, nil
}

// saveStatus 区分首次创建和后续更新。
func saveStatus(id string) int {
	if id == "" {
		return http.StatusCreated
	}
	return http.StatusOK
}

// respondWorkflow 保留公共响应与安全错误处理。
func respondWorkflow(w http.ResponseWriter, status int, result any, err error) {
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, status, result)
}
