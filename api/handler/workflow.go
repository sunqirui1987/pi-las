package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// WorkflowHandler 负责工作流的控制台草稿与固定版本接口。
type WorkflowHandler struct {
	service  *workflow.WorkflowService
	receipts Receipts
}

// NewWorkflowHandler 注入控制台服务与回执仓储。
func NewWorkflowHandler(service *workflow.WorkflowService, receipts Receipts) *WorkflowHandler {
	return &WorkflowHandler{service: service, receipts: receipts}
}

// List 返回当前工作台的工作流列表。
func (h *WorkflowHandler) List(w http.ResponseWriter, r *http.Request) {
	drafts, err := h.service.List(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, map[string]any{"items": drafts})
}

// createWorkflow 只接收新工作流的名称。
type createWorkflow struct {
	Name string `json:"name"`
}

// Create 按名称创建空白草稿，并重放重复提交。
func (h *WorkflowHandler) Create(w http.ResponseWriter, r *http.Request) {
	var input createWorkflow
	if err := decodeRequest(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	writeOnce(w, r, h.receipts, authz.EditWorkflow, "workflow.create", "", http.StatusCreated, input, func(ctx context.Context) (workflow.Draft, error) {
		return h.service.Create(ctx, input.Name)
	})
}

// Draft 读取服务器确认的草稿与修订。
func (h *WorkflowHandler) Draft(w http.ResponseWriter, r *http.Request) {
	draft, err := h.service.Draft(r.Context(), r.PathValue("workflow_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, draft)
}

// saveDraft 保存客户端所见的旧修订及最新编辑。
type saveDraft struct {
	Revision int            `json:"revision"`
	Graph    workflow.Graph `json:"graph"`
}

// SaveDraft 避免旧编辑静默覆盖已确认的草稿。
func (h *WorkflowHandler) SaveDraft(w http.ResponseWriter, r *http.Request) {
	var input saveDraft
	if err := decodeRequest(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	if input.Revision < 1 {
		Error(w, domain.Problem("INVALID_INPUT", "revision", "必须提供正整数修订"))
		return
	}
	id := r.PathValue("workflow_id")
	writeOnce(w, r, h.receipts, authz.EditWorkflow, "workflow.save_draft", id, http.StatusOK, input, func(ctx context.Context) (workflow.Draft, error) {
		return h.service.SaveDraft(ctx, id, input.Revision, input.Graph)
	})
}

// decodeRequest 先验证请求格式与大小，再严格解码为用例输入。
func decodeRequest(w http.ResponseWriter, r *http.Request, target any) error {
	body, err := readJSON(w, r)
	if err != nil {
		return err
	}
	return decode(body, target)
}

// publishDraft 只接收操作者确认的草稿修订。
type publishDraft struct {
	Revision int `json:"revision"`
}

// PublishDraft 将指定草稿修订存入历史版本。
func (h *WorkflowHandler) PublishDraft(w http.ResponseWriter, r *http.Request) {
	if _, err := authz.Require(r.Context(), authz.ReadWorkflow); err != nil {
		Error(w, err)
		return
	}
	var input publishDraft
	if err := decodeRequest(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	if input.Revision < 1 {
		Error(w, domain.Problem("INVALID_INPUT", "revision", "必须提供正整数修订"))
		return
	}
	id := r.PathValue("workflow_id")
	writeOnce(w, r, h.receipts, authz.PublishWorkflow, "workflow.publish_draft", id, http.StatusCreated, input, func(ctx context.Context) (workflow.Version, error) {
		return h.service.PublishDraft(ctx, id, input.Revision)
	})
}

// Version 返回与指定编号完全匹配的已发布工作流。
func (h *WorkflowHandler) Version(w http.ResponseWriter, r *http.Request) {
	number, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || number < 1 {
		Error(w, domain.Problem("INVALID_INPUT", "version", "版本必须是正整数"))
		return
	}
	version, err := h.service.Version(r.Context(), r.PathValue("workflow_id"), number)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, version)
}
