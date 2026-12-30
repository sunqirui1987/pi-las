// 本文件验证发布契约在网关装配时即可离线检查，无需提交测试任务。
package operator_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/annotationquality"
	"github.com/sunqirui1987/pi-las/api/testutil/greeting"
)

// TestNodeReleaseContracts 拒绝示例类型不符、未声明依赖或无法校验片段的发布。
func TestNodeReleaseContracts(t *testing.T) {
	entries := builtin.Tasks(nil, nil, nil)
	if _, err := operator.NewTaskCatalog(nil, entries...); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		badExample := entry
		badExample.Definition.ExampleInput = json.RawMessage("null")
		if entry.Definition.InputType == "null" {
			badExample.Definition.ExampleInput = json.RawMessage("false")
		}
		if _, err := operator.NewTaskCatalog(nil, badExample); err == nil {
			t.Fatalf("%s 的错误示例未被拒绝", entry.Definition.ID)
		}
		if !entry.Definition.EpisodeVideo {
			continue
		}
		unbound := entry
		unbound.Definition.Dependency.Connection = ""
		if _, err := operator.NewTaskCatalog(nil, unbound); err == nil {
			t.Fatal("视频算子必须绑定模型连接")
		}
		entry.Implementation = &greeting.Task{}
		if _, err := operator.NewTaskCatalog(nil, entry); err == nil {
			t.Fatal("视频算子必须能校验内部片段输入")
		}
	}
}

// TestInvalidPublishedExamples 纯校验示例和映射，不执行算子或访问云服务。
func TestInvalidPublishedExamples(t *testing.T) {
	blank := greeting.Definition()
	blank.ExampleInput = json.RawMessage(`"  "`)
	duplicate := greeting.Definition()
	duplicate.Parameters = []operator.Parameter{{Name: "same"}, {Name: "same"}}
	ambiguous := greeting.Definition()
	ambiguous.JSONResultField = "summary"
	invalidReuse := greeting.Definition()
	invalidReuse.Dependency.ConfigRevision = ""
	external := greeting.Definition()
	external.ExternalData = "模拟外发"
	for _, def := range []operator.TaskDefinition{blank, duplicate, ambiguous, invalidReuse, external} {
		entry := operator.Registration{Definition: def, Implementation: greeting.NewTask()}
		if _, err := operator.NewTaskCatalog(nil, entry); err == nil {
			t.Fatalf("无效声明通过了离线校验：%s", def.ID)
		}
	}
}

// TestExampleWithModel 生成独立示例副本时不得更改大整数或原始模型字段。
func TestExampleWithModel(t *testing.T) {
	def := operator.TaskDefinition{
		TaskExecution: operator.TaskExecution{ModelField: "model_name"},
		ExamplePair:   operator.ExamplePair{ExampleInput: json.RawMessage(`{"model_name":"example","index":9007199254740993}`)},
	}
	def.TestExamples = []operator.TestExample{{Name: "模板", ExamplePair: def.ExamplePair}}
	data, err := def.WithExampleModel("local")
	if err != nil || string(data.ExampleInput) != `{"index":9007199254740993,"model_name":"local"}` || string(def.ExampleInput) != `{"model_name":"example","index":9007199254740993}` {
		t.Fatal("替换模型不应改变模板和其他字段的精度")
	}
	if !bytes.Equal(data.TestExamples[0].ExampleInput, data.ExampleInput) || !bytes.Equal(def.TestExamples[0].ExampleInput, def.ExampleInput) {
		t.Fatal("模板应使用同一个默认模型且不得改写原声明")
	}
	def.ModelField = "missing"
	if _, err := def.WithExampleModel("local"); err == nil {
		t.Fatal("不能自动向示例注入未声明的字段")
	}
}

// TestPresentationContract 覆盖发布校验，缺失模板输出、无效格式和未注册视图不得进入目录。
func TestPresentationContract(t *testing.T) {
	missing := annotationquality.Definition()
	missing.TestExamples[1].ExampleOutput = nil
	duplicate := annotationquality.Definition()
	duplicate.TestExamples[2].Name = duplicate.TestExamples[1].Name
	mismatched := annotationquality.Definition()
	mismatched.ExamplePair = mismatched.TestExamples[1].ExamplePair
	noDemo := annotationquality.Definition()
	noDemo.VideoDemo = nil
	badView := annotationquality.Definition()
	badView.ResultView = "missing"
	for _, def := range []operator.TaskDefinition{missing, duplicate, mismatched, noDemo, badView} {
		if _, err := operator.PublishedIDs([]operator.TaskDefinition{def}); err == nil {
			t.Fatalf("%s 的错误展示声明未被拒绝", def.ID)
		}
	}
}

// TestPublicDefinitions 核对发布清单、扁平 JSON 与服务端执行配置的隔离。
func TestPublicDefinitions(t *testing.T) {
	ids, err := builtin.IDs()
	if err != nil || len(ids) != 6 || slices.Contains(ids, "hello_world") || slices.Contains(ids, greeting.ID) {
		t.Fatalf("正式清单包含非业务算子或缺少声明：%v", err)
	}
	for _, entry := range builtin.Tasks(nil, nil, nil) {
		def := entry.Definition
		raw, err := json.Marshal(def)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"operator_id", "name", "category", "description", "parameters", "input_type", "example_input", "example_output", "external_action"} {
			if fields[key] == nil {
				t.Fatalf("%s 缺少展示字段 %s", def.ID, key)
			}
		}
		for _, removed := range []string{"tos://", "output_tos_path", "tos_url", "ark_api_key", "custom_checks"} {
			if bytes.Contains(raw, []byte(removed)) {
				t.Fatalf("%s 的公开定义仍包含已移除的参数或地址格式 %s", def.ID, removed)
			}
		}
		if fields["TaskExecution"] != nil || fields["Dependency"] != nil || bytes.Contains(raw, []byte(def.Dependency.ConfigRevision)) {
			t.Fatalf("%s 暴露了内部执行配置", def.ID)
		}
	}
}
