// 本文件服务控制台的格式、目录选择与正式结果区预留。
package handler

import (
	"context"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// datasetFormatOption 是控制台可选的格式标识和显示名称。
type datasetFormatOption struct {
	Value dataset.Format `json:"value"`
	Label string         `json:"label"`
}

// Formats 返回当前已支持的格式，不列出未实现的转换格式。
func (h *DatasetHandler) Formats(w http.ResponseWriter, r *http.Request) {
	if _, err := authz.Require(r.Context(), authz.ReadDataset); err != nil {
		Error(w, err)
		return
	}
	response := struct {
		Items []datasetFormatOption `json:"items"`
	}{Items: []datasetFormatOption{{Value: dataset.LeRobotV3, Label: "LeRobot V3"}}}
	Respond(w, http.StatusOK, response)
}

// Directories 逐层返回源目录的子目录；每页都按当前登录范围授权。
func (h *DatasetHandler) Directories(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	location := kodo.Location{ConnectionID: query.Get("connection_id"), Bucket: query.Get("bucket"), Prefix: query.Get("prefix")}
	page, err := h.service.Directories(r.Context(), location, query.Get("marker"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, page)
}

// CheckDirectory 在登记前验证所选目录并返回修订；该 POST 不持久化资源。
func (h *DatasetHandler) CheckDirectory(w http.ResponseWriter, r *http.Request) {
	var input dataset.Registration
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	check, err := h.service.CheckDirectory(r.Context(), input)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, check)
}

// ResultLocations 只返回可创建待写入目标的结果区，不返回云端访问地址。
func (h *DatasetHandler) ResultLocations(w http.ResponseWriter, r *http.Request) {
	items, err := h.targets.Locations(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, struct {
		Items []kodo.Location `json:"items"`
	}{Items: items})
}

// CreateTarget 原子登记待写入数据集和幂等回执。
func (h *DatasetHandler) CreateTarget(w http.ResponseWriter, r *http.Request) {
	var input dataset.TargetInput
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return
	}
	input = input.Normalized()
	if err := h.targets.Validate(r.Context(), input); err != nil {
		Error(w, err)
		return
	}
	writeOnce(w, r, h.receipts, authz.RegisterDataset, "dataset.create_target", "", http.StatusCreated, input, func(ctx context.Context) (datasetRegistered, error) {
		id, err := h.targets.Create(ctx, input)
		return datasetRegistered{ID: id}, err
	})
}
