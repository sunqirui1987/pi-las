// 本文件确保验收使用登记编号，不泄露配置或读取本地清单。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// TestSampleBindings 核对单条、全量与多路追加的输入来源。
func TestSampleBindings(t *testing.T) {
	var out bytes.Buffer
	var flows []workflow.Detail
	for i := range sampleInputs {
		flows = append(flows, workflow.Detail{
			Summary:  workflow.Summary{ID: fmt.Sprintf("flow-%d", i)},
			Revision: i + 1,
		})
	}
	items := make(map[string]dataset.Dataset)
	for _, spec := range recordings {
		items[spec.key] = dataset.Dataset{ID: spec.key}
		items[spec.key+"-full"] = dataset.Dataset{ID: spec.key + "-full"}
	}
	if err := writeBindings(&out, flows, items); err != nil {
		t.Fatal(err)
	}
	raw := out.Bytes()
	var saved []sampleBinding
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 11 || saved[0].Dataset != "d1" || saved[10].Dataset != "d1-full" || saved[10].Revision != 11 || len(saved[10].Inputs) != 3 || saved[10].Inputs["d2"] != "d2-full" {
		t.Fatal("工作流与样例输入不匹配")
	}
	delete(items, "d3-full")
	if err := writeBindings(&out, flows, items); err == nil {
		t.Fatal("缺失追加来源仍写入清单")
	}
}
