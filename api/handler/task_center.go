// 本文件提供任务中心的只读控制台入口。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/taskcenter"
)

// TaskCenterHandler 将列表请求交给任务中心服务。
type TaskCenterHandler struct {
	tasks *taskcenter.Service
}

// NewTaskCenterHandler 注入只读任务查询。
func NewTaskCenterHandler(tasks *taskcenter.Service) *TaskCenterHandler {
	return &TaskCenterHandler{tasks: tasks}
}

// List 返回当前登录账号的分页摘要。
func (h *TaskCenterHandler) List(w http.ResponseWriter, r *http.Request) {
	page, err := h.tasks.List(r.Context(), r.URL.Query().Get("cursor"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, page)
}
