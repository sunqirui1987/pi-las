// Package contracts 从内嵌协议编译 JSON Schema，不访问网络或本地外部资源。
package contracts

import (
	"errors"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// schemaURL 为内存中的协议分配固定基准地址，供本地 JSON Pointer 解析。
const schemaURL = "https://pi-las.invalid/schema.json"

// localOnly 拒绝从算子声明或协议引用加载外部资源。
type localOnly struct{}

// Load 拒绝所有未显式加入编译器的外部引用。
func (localOnly) Load(string) (any, error) {
	return nil, errors.New("Schema 不支持外部引用")
}

// Compile 编译算子声明的参数 Schema，不输出声明或校验值。
func Compile(document map[string]any) (*jsonschema.Schema, error) {
	return compileAt(document, "")
}

// compileAt 同时保留完整文档与目标路径，以正确解析同一文档的组件引用。
func compileAt(document any, pointer string) (*jsonschema.Schema, error) {
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.AssertFormat()
	compiler.UseLoader(localOnly{})
	if err := compiler.AddResource(schemaURL, document); err != nil {
		return nil, errors.New("无法装载 Schema 文档")
	}
	schema, err := compiler.Compile(schemaURL + pointer)
	if err != nil {
		return nil, errors.New("无法编译 Schema，请检查声明和本地引用")
	}
	return schema, nil
}

// Field 提取首个校验错误的字段路径，不返回实际值或完整错误详情。
func Field(err error) string {
	var invalid *jsonschema.ValidationError
	if !errors.As(err, &invalid) {
		return ""
	}
	for len(invalid.Causes) > 0 {
		invalid = invalid.Causes[0]
	}
	return strings.Join(invalid.InstanceLocation, ".")
}
