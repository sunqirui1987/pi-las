package router

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/handler"
)

// registerCanvasAssistant 将会话限定为同源控制台的个人工作流。
func registerCanvasAssistant(mux *http.ServeMux, h *handler.AssistantHandler, protect func(http.HandlerFunc) http.Handler) {
	const path = "/internal/workflows/{workflow_id}/assistant"
	mux.Handle("GET "+path+"/status", protect(h.Status))
	mux.Handle("POST "+path+"/turns", protect(h.Start))
	mux.Handle("GET "+path+"/turns/{turn_id}/events", protect(h.Events))
	mux.Handle("POST "+path+"/turns/{turn_id}/stop", protect(h.Stop))
	mux.Handle("POST "+path+"/candidates/{candidate_id}/apply", protect(h.Apply))
	mux.Handle("POST "+path+"/candidates/{candidate_id}/dismiss", protect(h.Dismiss))
}
