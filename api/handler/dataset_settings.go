// 本文件接收控制台已登记数据集的编辑与删除操作。
package handler

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// Update 严格接收编辑表单，将修改和回执一并提交。
func (h *DatasetHandler) Update(w http.ResponseWriter, r *http.Request) {
	var input dataset.Edit
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	input.Metadata = input.Metadata.Normalized()
	id := r.PathValue("dataset_id")
	if input.Directory != nil {
		h.updateRecording(w, r, id, input)
		return
	}
	commit := func(ctx context.Context) (datasetRegistered, error) {
		return datasetRegistered{ID: id}, h.service.UpdateMetadata(ctx, id, input.Metadata)
	}
	writeOnce(w, r, h.receipts, "dataset.update_metadata", id, http.StatusOK, input, commit)
}

// updateRecording 只在需要新提交时复查云端对象，重放沿用原回执。
func (h *DatasetHandler) updateRecording(w http.ResponseWriter, r *http.Request, id string, input dataset.Edit) {
	if err := h.service.ValidateEditDirectory(r.Context(), input); err != nil {
		Error(w, err)
		return
	}
	var prepared dataset.RecordingEdit
	check := func(ctx context.Context) error {
		var err error
		prepared, err = h.service.PrepareEditDirectory(ctx, id, input)
		return err
	}
	commit := func(ctx context.Context) (datasetRegistered, error) {
		return datasetRegistered{ID: id}, h.service.CommitEditDirectory(ctx, id, prepared)
	}
	writeOncePrepared(w, r, h.receipts, "dataset.update_metadata", id, http.StatusOK, input, check, commit)
}

// Delete 返回移除登记的回执；重放时无需再次查找已删除的记录。
func (h *DatasetHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("dataset_id")
	commit := func(ctx context.Context) (datasetRegistered, error) {
		return datasetRegistered{ID: id}, h.service.Delete(ctx, id)
	}
	saved := writeOncePrepared(w, r, h.receipts, "dataset.delete", id, http.StatusOK, nil, nil, commit)
	if saved != nil {
		logging.FromContext(r.Context()).InfoContext(r.Context(), "dataset.delete_receipt", "dataset_id", id)
	}
}

// RetryConversion 在回执事务内核对来源和失败状态，不接受客户端指定文件或存储位置。
func (h *DatasetHandler) RetryConversion(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Revision string `json:"revision"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("dataset_id")
	commit := func(ctx context.Context) (datasetRegistered, error) {
		return datasetRegistered{ID: id}, h.service.RetryConversion(ctx, id, input.Revision)
	}
	writeOnce(w, r, h.receipts, "dataset.retry_conversion", id, http.StatusOK, input, commit)
}
