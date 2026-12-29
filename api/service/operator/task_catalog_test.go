// 本文件验证发布契约在网关装配时即可离线检查，无需提交测试任务。
package operator_test

import (
	"encoding/json"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/operator/helloworld"
)

// TestNodeReleaseContracts 拒绝示例类型不符、未声明依赖或无法校验片段的发布。
func TestNodeReleaseContracts(t *testing.T) {
	entries := builtin.Tasks(nil, nil)
	if _, err := operator.NewTaskCatalog(nil, entries...); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		badExample := entry
		badExample.Definition.Example = json.RawMessage("null")
		if entry.Definition.InputType == "null" {
			badExample.Definition.Example = json.RawMessage("false")
		}
		if _, err := operator.NewTaskCatalog(nil, badExample); err == nil {
			t.Fatalf("%s 的错误示例未被拒绝", entry.Definition.ID)
		}
		if !entry.Definition.EpisodeVideo {
			continue
		}
		unbound := entry
		unbound.Definition.Dependency.RequiresModelConnection = false
		if _, err := operator.NewTaskCatalog(nil, unbound); err == nil {
			t.Fatal("视频算子必须绑定模型连接")
		}
		entry.Implementation = &helloworld.Task{}
		if _, err := operator.NewTaskCatalog(nil, entry); err == nil {
			t.Fatal("视频算子必须能校验内部片段输入")
		}
	}
}

// TestInvalidPublishedExamples 纯校验示例和映射，不执行算子或写入资格。
func TestInvalidPublishedExamples(t *testing.T) {
	blank := helloworld.Definition()
	blank.Example = json.RawMessage(`"  "`)
	duplicate := helloworld.Definition()
	duplicate.Parameters = []operator.Parameter{{Name: "same"}, {Name: "same"}}
	ambiguous := helloworld.Definition()
	ambiguous.JSONResultField = "summary"
	invalidReuse := helloworld.Definition()
	invalidReuse.Dependency.ConfigRevision = ""
	external := helloworld.Definition()
	external.ExternalData = "模拟外发"
	for _, def := range []operator.TaskDefinition{blank, duplicate, ambiguous, invalidReuse, external} {
		entry := operator.Registration{Definition: def, Implementation: helloworld.NewTask()}
		if _, err := operator.NewTaskCatalog(nil, entry); err == nil {
			t.Fatalf("无效声明通过了离线校验：%s", def.ID)
		}
	}
}

// TestExampleWithModel 生成独立示例副本时不得更改大整数或原始模型字段。
func TestExampleWithModel(t *testing.T) {
	def := operator.TaskDefinition{
		ModelField: "model_name",
		Example:    json.RawMessage(`{"model_name":"example","index":9007199254740993}`),
	}
	data, err := def.ExampleWithModel("local")
	if err != nil || string(data) != `{"index":9007199254740993,"model_name":"local"}` || string(def.Example) != `{"model_name":"example","index":9007199254740993}` {
		t.Fatal("替换模型不应改变模板和其他字段的精度")
	}
	def.ModelField = "missing"
	if _, err := def.ExampleWithModel("local"); err == nil {
		t.Fatal("不能自动向示例注入未声明的字段")
	}
}
