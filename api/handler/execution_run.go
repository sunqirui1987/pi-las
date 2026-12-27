// 本文件转换正式运行及普通算子独立测试的请求与安全回执。
package handler

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/service/execution"
)

// executionRuns 只开放受理与查询，不让路由直接领取或恢复运行。
type executionRuns interface {
	// Prepare 校验固定版本和输出授权并冻结完整输入，只准备计划，不受理运行。
	Prepare(context.Context, execution.Selection, execution.Input) (execution.Prepared, error)
	// Enqueue 持久化计划及运行状态；运行与幂等回执提交后才向调用者确认受理。
	Enqueue(context.Context, execution.Prepared) (execution.View, error)
	// Get 按共享范围及提交方式读取指定运行和节点状态；隔离测试还需匹配发起人。
	Get(context.Context, execution.Selection, string) (execution.View, error)
	// History 读取指定共享工作流最近的控制台运行，不包含独立测试。
	History(context.Context, string) ([]execution.View, error)
}

// ExecutionHandler 受理运行、展示状态和读取共享历史，不执行外部算子。
type ExecutionHandler struct {
	service  executionRuns
	receipts Receipts
}

// NewExecutionHandler 装配运行服务和幂等回执。
func NewExecutionHandler(service executionRuns, receipts Receipts) *ExecutionHandler {
	return &ExecutionHandler{service: service, receipts: receipts}
}

// SubmitWorkflow 只接受一个已保存版本、一个真实输入和一个结果目标。
func (h *ExecutionHandler) SubmitWorkflow(w http.ResponseWriter, r *http.Request) {
	h.submit(w, r, selectRun(r, execution.WorkflowKind))
}

// SubmitOperator 接收指定公开算子版本的完整数据集请求。
func (h *ExecutionHandler) SubmitOperator(w http.ResponseWriter, r *http.Request) {
	h.submit(w, r, selectRun(r, execution.OperatorKind))
}

// SubmitTest 对管理员开放代码算子的独立测试。
func (h *ExecutionHandler) SubmitTest(w http.ResponseWriter, r *http.Request) {
	h.submit(w, r, selectRun(r, execution.TestKind))
}

// consoleWorkflowInput 只接收结果区标识，由服务端为本次运行分配目录。
type consoleWorkflowInput struct {
	WorkflowVersion    int    `json:"workflow_version"`
	DatasetID          string `json:"dataset_id"`
	ResultConnectionID string `json:"result_connection_id"`
	ConfirmExternal    bool   `json:"confirm_external"`
}

// consoleTestInput 只接收独立测试需要的参数和目标，不接受工作流字段。
type consoleTestInput struct {
	DatasetID          string         `json:"dataset_id"`
	ResultConnectionID string         `json:"result_connection_id"`
	ConfirmExternal    bool           `json:"confirm_external"`
	Parameters         map[string]any `json:"parameters,omitempty"`
}

// submit 先准备外部输入，运行记录与幂等回执一并提交。
func (h *ExecutionHandler) submit(w http.ResponseWriter, r *http.Request, selection execution.Selection) {
	identity, err := execution.Authorize(r.Context(), selection.Kind)
	if err != nil {
		Error(w, err)
		return
	}
	var input execution.Input
	var form any = &input
	if identity.Kind == auth.ConsoleSession {
		switch selection.Kind {
		case execution.WorkflowKind:
			form = &consoleWorkflowInput{}
		case execution.TestKind:
			form = &consoleTestInput{}
		}
	}
	if err := ReadFormLimit(w, r, form, 4096); err != nil {
		Error(w, err)
		return
	}
	switch console := form.(type) {
	case *consoleWorkflowInput:
		input = execution.Input{
			WorkflowVersion:    console.WorkflowVersion,
			DatasetID:          console.DatasetID,
			ResultConnectionID: console.ResultConnectionID,
			ConfirmExternal:    console.ConfirmExternal,
		}
	case *consoleTestInput:
		input = execution.Input{
			DatasetID:          console.DatasetID,
			ResultConnectionID: console.ResultConnectionID,
			ConfirmExternal:    console.ConfirmExternal,
			Parameters:         console.Parameters,
		}
	}
	var prepared execution.Prepared
	prepare := func(ctx context.Context) error {
		var err error
		prepared, err = h.service.Prepare(ctx, selection, input)
		return err
	}
	writeForIdentity(w, r, h.receipts, identity, "execution."+string(identity.Kind)+"."+selection.Kind, selection.ID, http.StatusAccepted, []any{selection.Version, form}, prepare, func(ctx context.Context) (execution.View, error) {
		return h.service.Enqueue(ctx, prepared)
	})
}

// GetClient 只允许原客户 Key 查询自己创建的正式运行。
func (h *ExecutionHandler) GetClient(w http.ResponseWriter, r *http.Request) {
	h.get(w, r, execution.Selection{Kind: execution.OperatorKind})
}

// GetWorkflow 读取同一共享工作流在工作台发起的运行。
func (h *ExecutionHandler) GetWorkflow(w http.ResponseWriter, r *http.Request) {
	h.get(w, r, selectRun(r, execution.WorkflowKind))
}

// GetTest 读取原管理员从同一算子版本发起的测试。
func (h *ExecutionHandler) GetTest(w http.ResponseWriter, r *http.Request) {
	h.get(w, r, selectRun(r, execution.TestKind))
}

// get 读取安全状态，不触发执行或重试。
func (h *ExecutionHandler) get(w http.ResponseWriter, r *http.Request, selection execution.Selection) {
	view, err := h.service.Get(r.Context(), selection, r.PathValue("run_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, view)
}

// History 返回当前共享工作流最近的工作台运行摘要。
func (h *ExecutionHandler) History(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.History(r.Context(), r.PathValue("workflow_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, map[string][]execution.View{"items": items})
}

// selectRun 从路由捕获值构建精确的版本标识。
func selectRun(r *http.Request, kind string) execution.Selection {
	if kind == execution.WorkflowKind {
		return execution.Selection{Kind: kind, ID: r.PathValue("workflow_id")}
	}
	return execution.Selection{Kind: kind, ID: r.PathValue("operator_id"), Version: r.PathValue("operator_version")}
}
