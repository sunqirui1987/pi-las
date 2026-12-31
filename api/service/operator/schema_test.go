// 本文件验证算子发布契约和字段值的边界，不依赖网关、存储和模型。
package operator

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestWorkflowSchemaDeclaration 确认独立算子可不声明模板，错误模板不可发布。
func TestWorkflowSchemaDeclaration(t *testing.T) {
	def := TaskDefinition{TaskInput: TaskInput{InputType: "object"}}
	if def.validateSchema() != nil || def.UsesClip() {
		t.Fatal("独立算子不应被要求提供工作流模板")
	}
	base := WorkflowTemplate{
		ID:      "run",
		Name:    "测试",
		Inputs:  []Field{{Path: "/text", Type: "string", Default: []byte(`""`)}},
		Outputs: []Field{{Type: "object"}},
	}
	def.Workflow = &WorkflowSchema{Version: 1, Templates: []WorkflowTemplate{base}}
	if err := def.validateSchema(); err != nil {
		t.Fatal(err)
	}
	for _, inputs := range [][]Field{
		{{Type: "object"}, {Path: "/x", Type: "string"}},
		{{Path: "/a", Type: "object"}, {Path: "/a/b", Type: "string"}},
		{{Path: "/x", Type: "array"}, {Path: "/x", Type: "string"}},
		{{Path: "/x", Type: "string", Default: []byte("false")}},
		{{Path: "/x", Type: "string", Source: "constant"}},
		{{Path: "/x", Type: "string", Source: "unknown"}},
		{{Path: "/x", Type: "string", Select: "/tasks"}},
		{{Path: "/x", Type: "string", Accepts: "actions.v1"}},
		{{Path: "/x", Type: "integer", Item: "boolean"}},
		{{Path: "/x", Type: "integer", Enum: []string{"x"}}},
		{{Path: "/x", Type: "string", Min: 3, Max: 1}},
		{{Path: "/x", Type: "number", Max: 1}},
		{{Path: "/x", Type: "video", Source: "camera"}},
		{{Path: "/video", Type: "video", Source: "camera"}},
	} {
		def.Workflow.Templates[0].Inputs = inputs
		if def.validateSchema() == nil {
			t.Errorf("接受了无效目标 %+v", inputs)
		}
	}
	def.Workflow.Templates = []WorkflowTemplate{base, base}
	if def.validateSchema() == nil {
		t.Fatal("未拦截重复模板")
	}
}

// TestFieldJSONBoundaries 区分缺失、显式空值和各类零值，保留精确整数。
func TestFieldJSONBoundaries(t *testing.T) {
	for _, test := range []struct {
		field Field
		raw   string
		want  bool
	}{
		{Field{Type: "string"}, "", false},
		{Field{Type: "string"}, "null", false},
		{Field{Type: "string", Nullable: true}, "null", true},
		{Field{Type: "string"}, `""`, true},
		{Field{Type: "string", Min: 1, Max: 1}, `"杯"`, true},
		{Field{Type: "string", Enum: []string{"a"}}, `"b"`, false},
		{Field{Type: "integer"}, "0", true},
		{Field{Type: "integer"}, "9007199254740993", true},
		{Field{Type: "integer"}, "0.1", false},
		{Field{Type: "array", Item: "object"}, "[]", true},
		{Field{Type: "array", Item: "object"}, "[false]", false},
		{Field{Type: "boolean"}, "false", true},
	} {
		if test.field.Check(json.RawMessage(test.raw)) != test.want {
			t.Errorf("错误的取值判定 %s %q", test.field.Type, test.raw)
		}
	}
	for _, raw := range []string{`{"x":{"a":1,"\u0061":2}}`, "[] []", "[", strings.Repeat("[", 65) + strings.Repeat("]", 65)} {
		if UniqueJSON([]byte(raw)) {
			t.Fatal("接受有歧义或越界的 JSON")
		}
	}
	if !ValidPath(strings.Repeat("/a", 16)) || ValidPath(strings.Repeat("/a", 17)) || !ValidPath("/"+strings.Repeat("b", 511)) || ValidPath("/"+strings.Repeat("b", 512)) {
		t.Fatal("JSON Pointer 长度或层数边界错误")
	}
}

// TestVideoModelName 拒绝误填的账号、占位值及过长输入，允许服务商命名空间与版本。
func TestVideoModelName(t *testing.T) {
	for _, model := range []string{"", ExampleModelPlaceholder, "member@example.test", "model\nname", strings.Repeat("测", 129)} {
		if ValidModelName(model) {
			t.Fatal("接受了无效模型名称")
		}
	}
	for _, model := range []string{"vendor/model-name", "video@v2.1", "video-模型"} {
		if !ValidModelName(model) {
			t.Fatal("拒绝了有效模型名称")
		}
	}
}
