// 本文件提供已入库数据集的有界预览。
package handler

import "net/http"

// PreviewDataset 返回登记目录的当前预览，不修改既有快照。
func (h *DatasetHandler) PreviewDataset(w http.ResponseWriter, r *http.Request) {
	preview, err := h.service.PreviewDataset(r.Context(), r.PathValue("dataset_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, preview)
}
