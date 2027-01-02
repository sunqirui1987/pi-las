// 本文件把已核对的样例输入交给本地验收程序，不导出存储位置、会话或凭证。
package main

import (
	"encoding/json"
	"errors"
	"os"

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

// writeBindings 只创建新文件，写入失败时不允许验收继续提交。
func writeBindings(path string, details []workflow.Detail, items map[string]dataset.Dataset) error {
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
	failure := domain.Problem("INVALID_INPUT", "bindings", "无法新建或写入验收输入清单")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return failure
	}
	if err := errors.Join(json.NewEncoder(file).Encode(bindings), file.Close()); err != nil {
		return failure
	}
	return nil
}
