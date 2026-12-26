// Package operator 验证画布目录只公开当前内置节点。
package operator

import "testing"

// TestBuiltinsOnlyExposeDatasetNodes 验证废弃版本不可解析，当前节点只声明数据集端口。
func TestBuiltinsOnlyExposeDatasetNodes(t *testing.T) {
	catalog := Builtins()
	for _, current := range catalog.List("", "") {
		if _, err := catalog.Get(current.ID, "1"); !VersionMissing(err) {
			t.Fatalf("仍能读取废弃内置版本 %s: %v", current.ID, err)
		}
		for name, port := range current.Inputs {
			if name != "input" || port.DataType != LeRobotDataset || port.Unit != DatasetUnit || !port.Required {
				t.Fatalf("内置节点 %s 的输入未采用数据集契约: %#v", current.ID, port)
			}
		}
		for name, port := range current.Outputs {
			if name != "output" || port.DataType != LeRobotDataset || port.Unit != DatasetUnit || !port.Required {
				t.Fatalf("内置节点 %s 的输出未采用数据集契约: %#v", current.ID, port)
			}
		}
	}
	readers := catalog.List(Read, "")
	if len(readers) != 1 || readers[0].Version != DatasetNodeVersion || len(readers[0].Outputs) != 1 {
		t.Fatalf("画布目录必须包含且只包含当前数据集输入: %#v", readers)
	}
}
