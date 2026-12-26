package contracts

import (
	"bytes"
	"net/url"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	spec "github.com/sunqirui1987/pi-las/prd"
)

// PublicSchema 编译客户协议中的具名组件。
func PublicSchema(name string) (*jsonschema.Schema, error) {
	return openAPIAt(spec.Public, "components", "schemas", name)
}

// ServiceSchema 编译算子服务协议中的具名组件。
func ServiceSchema(name string) (*jsonschema.Schema, error) {
	return openAPIAt(spec.Service, "components", "schemas", name)
}

// PublicRequest 编译已声明的客户 POST 请求体。
func PublicRequest(path string) (*jsonschema.Schema, error) {
	return openAPIAt(spec.Public, "paths", path, "post", "requestBody", "content", "application/json", "schema")
}

// PublicResponse 按客户协议路径、方法和状态编译 JSON 响应。
func PublicResponse(method, path string, status int) (*jsonschema.Schema, error) {
	return openAPIAt(spec.Public, "paths", path, strings.ToLower(method), "responses", strconv.Itoa(status), "content", "application/json", "schema")
}

// openAPIAt 按 JSON Pointer 转义路径段，不复制或改写协议信息。
func openAPIAt(raw []byte, segments ...string) (*jsonschema.Schema, error) {
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	var pointer strings.Builder
	for _, segment := range segments {
		pointer.WriteByte('/')
		pointer.WriteString(escape.Replace(segment))
	}
	fragment := url.URL{Fragment: pointer.String()}
	return compileAt(document, fragment.String())
}
