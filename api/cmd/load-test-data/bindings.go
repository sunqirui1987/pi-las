// 本文件把已核对的样例输入交给本地验收程序，不导出存储位置、会话或凭证。
package main

import (
	"encoding/json"
	"io"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// sampleBinding 固定一次导入得到的工作流修订和全部输入编号。
type sampleBinding struct {
	Workflow string            `json:"workflow_id"`
	Revision int               `json:"revision"`
	Dataset  string            `json:"dataset_id"`
	Inputs   map[string]string `json:"inputs"`
}

// writeBindings 向本次调用的私有管道交付编号，不保存本地数据集。
func writeBindings(out io.Writer, details []workflow.Detail, items map[string]dataset.Dataset) error {
	invalid := domain.Problem("INVALID_SAMPLE", "bindings", "验收输入不完整")
	if len(details) != len(sampleInputs) {
		return invalid
	}
	bindings := make([]sampleBinding, 0, len(details))
	for i, flow := range details {
		selection := sampleInputs[i]
		binding := sampleBinding{
			Workflow: flow.ID,
			Revision: flow.Revision,
			Dataset:  items[selection.main].ID,
			Inputs:   make(map[string]string),
		}
		if binding.Workflow == "" || binding.Revision < 1 || binding.Dataset == "" {
			return invalid
		}
		for _, key := range selection.extra {
			id := items[key+"-full"].ID
			if id == "" {
				return invalid
			}
			binding.Inputs[key] = id
		}
		bindings = append(bindings, binding)
	}
	return json.NewEncoder(out).Encode(bindings)
}
