// Package operator 定义公开算子版本、固定版本的执行契约及平台内置端口。
package operator

import (
	"fmt"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/contracts"
)

const (
	// Read 从固定快照读取输入。
	Read = "pi.dataset_read"
	// DatasetNodeVersion 是内置节点当前的数据集端口版本。
	DatasetNodeVersion = "2"
)

// Port 描述清单类型、审查粒度和所需字段。
type Port struct {
	DataType string   `json:"data_type"`
	Unit     string   `json:"unit"`
	Fields   []string `json:"fields"`
	Required bool     `json:"required"`
}

// Version 只包含可向控制台和客户接口公开的信息。
type Version struct {
	ID           string          `json:"operator_id"`
	Version      string          `json:"version"`
	Name         string          `json:"name"`
	Inputs       map[string]Port `json:"inputs"`
	Outputs      map[string]Port `json:"outputs"`
	Parameters   map[string]any  `json:"parameters_schema"`
	Availability string          `json:"availability"`
	CallMode     string          `json:"call_mode"`
	Description  string          `json:"description"`
	Protocol     string          `json:"protocol_version"`
	Preview      string          `json:"preview"`
	Source       string          `json:"source"`
	ExternalData string          `json:"external_data,omitempty"`
	Category     string          `json:"category"`
}

// Catalog 提供当前进程可执行的内置算子，版本发布后不被草稿修改。
type Catalog struct {
	versions     map[string]Version
	registered   map[versionKey]registration
	latest       map[string]string
	verification VerificationStore
}

// Builtins 装配画布的数据集输入节点，业务算子由代码目录声明。
func Builtins() *Catalog {
	catalog := &Catalog{versions: make(map[string]Version)}
	outputs := map[string]Port{"output": DatasetPort()}
	catalog.add(Read, "数据集输入", "数据集节点", "绑定完整的 LeRobot V3 数据集，供数据集算子串联", map[string]Port{}, outputs, nil)
	return catalog
}

// add 统一构造内置版本的公共元数据。
func (c *Catalog) add(id, name, category, description string, inputs, outputs map[string]Port, properties map[string]any) {
	if properties == nil {
		properties = map[string]any{}
	}
	c.versions[id] = Version{
		ID: id, Name: name, Version: DatasetNodeVersion, Category: category, Description: description,
		Inputs: inputs, Outputs: outputs,
		Parameters:   map[string]any{"type": "object", "properties": properties, "additionalProperties": false},
		Availability: "AVAILABLE", CallMode: "SYNC", Protocol: "1", Preview: "TABLE", Source: "BUILTIN",
	}
}

// Get 查找完整版本，未知版本不会回退为最新的实现。
func (c *Catalog) Get(id, version string) (Version, error) {
	result, exists := c.versions[id]
	if exists && result.Version == version {
		return result, nil
	}
	return Version{}, domain.Problem("NOT_FOUND", "operator_id", "算子版本不存在")
}

// List 返回按算子标识排序的可见版本。
func (c *Catalog) List(query, category string) []Version {
	result := make([]Version, 0, len(c.versions))
	for _, version := range c.versions {
		if !matches(version, query, category) {
			continue
		}
		result = append(result, version)
	}
	sortVersions(result)
	return result
}

// ValidateParameters 校验可执行节点参数，用户声明不能加载远程 Schema。
func ValidateParameters(version Version, parameters map[string]any) error {
	if parameters == nil {
		parameters = map[string]any{}
	}
	schema, err := contracts.Compile(version.Parameters)
	if err != nil {
		return fmt.Errorf("编译内置算子参数: %w", err)
	}
	if err := schema.Validate(parameters); err != nil {
		return domain.Problem("INVALID_PARAMETER", contracts.Field(err), "算子参数不符合声明")
	}
	return nil
}
