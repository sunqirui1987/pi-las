// 本文件只处理工作流文件的控制台传输，画布校验和批量写入归定义服务。
package handler

import (
	"net/http"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// ExportWorkflows 返回可供成员核对固定参数的文件内容，下载与预览使用同一份字节。
func (h *WorkflowHandler) ExportWorkflows(w http.ResponseWriter, r *http.Request) {
	var input struct {
		IDs []string `json:"ids"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	result, err := h.flows.Export(r.Context(), input.IDs)
	respondResult(w, http.StatusOK, result, err)
}

// readWorkflowFiles 限制外层 JSON 转义开销，文件解码后的总量另由定义服务检查。
func readWorkflowFiles(w http.ResponseWriter, r *http.Request, target any) error {
	body, err := readJSONLimit(w, r, 9<<20)
	if err != nil {
		return err
	}
	if !utf8.Valid(body) || !operator.UniqueJSON(body) {
		return domain.Problem("INVALID_INPUT", "body", "请求编码无效或包含重复字段")
	}
	return decode(body, target)
}

// PreviewWorkflowImport 只返回逐项校验结果，不保留上传的文件。
func (h *WorkflowHandler) PreviewWorkflowImport(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Files []string `json:"files"`
	}
	if err := readWorkflowFiles(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	items, err := h.flows.PreviewImport(r.Context(), input.Files)
	respondResult(w, http.StatusOK, workflowItems[workflow.ImportPreview]{Items: items}, err)
}

// ImportWorkflows 以本次提交的原文和所选序号为准，只返回新建的工作流摘要。
func (h *WorkflowHandler) ImportWorkflows(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Files     []string                `json:"files"`
		Selection []workflow.ImportChoice `json:"selection"`
	}
	if err := readWorkflowFiles(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	items, err := h.flows.Import(r.Context(), input.Files, input.Selection)
	respondResult(w, http.StatusCreated, workflowItems[workflow.Summary]{Items: items}, err)
}
