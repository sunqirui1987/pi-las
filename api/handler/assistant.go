package handler

// 画布助手内部接口只传输本地事件和已确认草稿，不转发上游流。
import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/assistant"
)

// AssistantHandler 提供受项目认证保护的助手操作。
type AssistantHandler struct {
	service *assistant.Service
}

// NewAssistantHandler 注入助手服务。
func NewAssistantHandler(service *assistant.Service) *AssistantHandler {
	return &AssistantHandler{service: service}
}

// Status 返回全平台配置对当前工作流的可用状态。
func (h *AssistantHandler) Status(w http.ResponseWriter, r *http.Request) {
	ready, err := h.service.Status(r.Context(), r.PathValue("workflow_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, map[string]bool{"ready": ready})
}

// Start 接受一轮消息并返回本地引用，实际订阅不绑定此请求。
func (h *AssistantHandler) Start(w http.ResponseWriter, r *http.Request) {
	var input assistant.TurnInput
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	result, err := h.service.Start(r.Context(), r.PathValue("workflow_id"), input)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusAccepted, result)
}

// Events 按序补发本地事件；定期结束连接，重连会重新认证请求。
func (h *AssistantHandler) Events(w http.ResponseWriter, r *http.Request) {
	cursor := 0
	raw := r.URL.Query().Get("after")
	if raw == "" {
		raw = r.Header.Get("Last-Event-ID")
	}
	if raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			Error(w, domain.Problem("INVALID_INPUT", "after", "无效的事件游标"))
			return
		}
		cursor = value
	}
	workflowID, turnID := r.PathValue("workflow_id"), r.PathValue("turn_id")
	state, err := h.service.Events(r.Context(), workflowID, turnID)
	if err != nil {
		Error(w, err)
		return
	}
	if cursor > len(state.Events) {
		Error(w, domain.Problem("INVALID_INPUT", "after", "游标超过已保存事件"))
		return
	}
	if cursor == len(state.Events) && state.State != assistant.Running {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	stream := http.NewResponseController(w)
	if err := stream.Flush(); err != nil {
		return
	}
	interval := time.NewTicker(700 * time.Millisecond)
	defer interval.Stop()
	limit := time.NewTimer(10 * time.Second)
	defer limit.Stop()
	for {
		if cursor < len(state.Events) {
			next, err := sendAssistantEvents(w, state.Events, cursor)
			if err != nil || stream.Flush() != nil {
				return
			}
			cursor = next
		}
		if state.State != assistant.Running {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-limit.C:
			return
		case <-interval.C:
			state, err = h.service.Events(r.Context(), workflowID, turnID)
			if err != nil {
				return
			}
		}
	}
}

// sendAssistantEvents 写入已过滤的 JSON 事件，正文不会被解释成 SSE 指令。
func sendAssistantEvents(w http.ResponseWriter, events []assistant.Event, cursor int) (int, error) {
	for index := cursor; index < len(events); index++ {
		body, err := json.Marshal(events[index])
		if err != nil {
			return index, err
		}
		if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", index+1, body); err != nil {
			return index, err
		}
	}
	return len(events), nil
}

// Apply 仅在用户确认并提供候选基准修订时提交变更。
func (h *AssistantHandler) Apply(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Revision int `json:"expected_revision"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	result, err := h.service.Apply(r.Context(), r.PathValue("workflow_id"), r.PathValue("candidate_id"), input.Revision)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, result)
}

// Dismiss 只使候选失效。
func (h *AssistantHandler) Dismiss(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Dismiss(r.Context(), r.PathValue("workflow_id"), r.PathValue("candidate_id")); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Stop 中断此轮对话，不影响工作流执行。
func (h *AssistantHandler) Stop(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Stop(r.Context(), r.PathValue("workflow_id"), r.PathValue("turn_id")); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
