package admin

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// testOperatorConnection 探测服务健康，不调用算子或写入版本。
func (h *settingsHandler) testOperatorConnection(w http.ResponseWriter, r *http.Request) {
	var input operator.ConnectionProbeInput
	if !readForm(w, r, &input) {
		return
	}
	err := h.service.operators.TestConnection(r.Context(), input)
	respond(w, http.StatusNoContent, nil, err)
}

// listOperators 返回平台登记的版本，不返回调用配置。
func (h *settingsHandler) listOperators(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.operators.List(r.Context())
	respond(w, http.StatusOK, items, err)
}

// registerOperator 在共享范围内登记不可变版本。
func (h *settingsHandler) registerOperator(w http.ResponseWriter, r *http.Request) {
	identity, err := operator.PlatformIdentity(r.Context())
	if err != nil {
		handler.Error(w, err)
		return
	}
	var input operator.Registration
	if !readForm(w, r, &input) {
		return
	}
	identity.ProjectID = domain.WorkspaceID
	handler.WriteOnceFor(w, r, h.service.receipts, identity, "operator.register", http.StatusCreated, input, func(ctx context.Context) (operator.Version, error) {
		return h.service.operators.Register(ctx, input)
	})
}

// managedModels 返回算子可选的公开模型标识，不调用推理服务。
func (h *settingsHandler) managedModels(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.operators.ManagedModels(r.Context())
	respond(w, http.StatusOK, result, err)
}

// registerManagedOperator 只接收名称、模型和提示词；创建过程由持久化预约保护。
func (h *settingsHandler) registerManagedOperator(w http.ResponseWriter, r *http.Request) {
	var input operator.ManagedRegistration
	// 提示词允许 16000 字节；JSON 转义最多放大六倍，仍只开放固定大小的表单。
	if err := handler.ReadFormLimit(w, r, &input, 100<<10); err != nil {
		handler.Error(w, err)
		return
	}
	key, err := handler.IdempotencyKey(r)
	if err != nil {
		handler.Error(w, err)
		return
	}
	version, err := h.service.operators.RegisterManaged(r.Context(), input, key)
	respond(w, http.StatusCreated, version, err)
}
