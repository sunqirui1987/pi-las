// 本文件处理控制台数据集导入，独立于客户登记协议和历史交付。
package handler

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// ImportDirectory 创建待绑定记录，或引用已校验目录，不复制对象。
func (h *DatasetHandler) ImportDirectory(w http.ResponseWriter, r *http.Request) {
	var input dataset.DirectoryImport
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	input = input.Normalized()
	if err := h.service.ValidateDirectoryImport(r.Context(), input); err != nil {
		Error(w, err)
		return
	}
	h.importDataset(w, r, input)
}

// BindDirectory 校验录制后为同一条数据集记录绑定目录。
func (h *DatasetHandler) BindDirectory(w http.ResponseWriter, r *http.Request) {
	var input dataset.DirectoryBinding
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("dataset_id")
	registration, err := h.service.ValidateBinding(r.Context(), id, input)
	if err != nil {
		Error(w, err)
		return
	}
	var prepared dataset.PreparedImport
	check := func(ctx context.Context) error {
		var err error
		prepared, err = h.service.PrepareBinding(ctx, id, input, registration)
		return err
	}
	commit := func(ctx context.Context) (datasetRegistered, error) {
		return datasetRegistered{ID: id}, h.service.CommitBinding(ctx, id, prepared)
	}
	writeOncePrepared(w, r, h.receipts, authz.RegisterDataset, "dataset.bind_directory", id, http.StatusOK, input, check, commit)
}

// importDataset 在回执事务外读取存储，成功只提交资源和回执。
func (h *DatasetHandler) importDataset(w http.ResponseWriter, r *http.Request, input dataset.DirectoryImport) {
	var prepared dataset.PreparedImport
	check := func(ctx context.Context) error {
		var err error
		prepared, err = h.service.PrepareDirectory(ctx, input)
		return err
	}
	commit := func(ctx context.Context) (datasetRegistered, error) {
		id, err := h.service.CommitImport(ctx, prepared)
		return datasetRegistered{ID: id}, err
	}
	writeOncePrepared(w, r, h.receipts, authz.RegisterDataset, "dataset.import", "", http.StatusCreated, input, check, commit)
}
