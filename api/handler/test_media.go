// 本文件接收同源控制台的单个测试文件，不解析文件名或客户端目录。
package handler

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// UploadTestMedia 限长转交原始文件流，返回的单对象临时地址不得缓存。
func (h *DatasetHandler) UploadTestMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	media := storage.TestMedia{
		Format: r.Header.Get("X-File-Format"),
		Size:   r.ContentLength,
		Body:   limitBody(w, r.Body, dataset.MaxTestMediaBytes),
	}
	address, err := h.service.UploadTestMedia(r.Context(), r.Header.Get("X-Recording-ID"), media)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusCreated, struct {
		URL string `json:"url"`
	}{URL: address})
}
