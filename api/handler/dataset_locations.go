// 本文件服务控制台的授权目录选择和只读预检。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// Directories 逐层返回源目录的子目录；每页都按当前登录范围授权。
func (h *DatasetHandler) Directories(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	location := storage.Location{ConnectionID: query.Get("connection_id"), Bucket: query.Get("bucket"), Prefix: query.Get("prefix")}
	page, err := h.service.Directories(r.Context(), location, query.Get("marker"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, page)
}

// CheckDirectory 在登记前验证所选目录并返回修订；该 POST 不持久化资源。
func (h *DatasetHandler) CheckDirectory(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Location storage.Location `json:"location"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	check, err := h.service.CheckDirectory(r.Context(), input.Location)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, check)
}
