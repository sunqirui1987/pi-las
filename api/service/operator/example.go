// 本文件只填充展示用的模型示例，不改写用户提交的业务输入。
package operator

import (
	"encoding/json"
	"fmt"
	"slices"
)

// ExampleModelPlaceholder 是提示用户填写实际模型 ID 的示例值。
const ExampleModelPlaceholder = "YOUR_VIDEO_MODEL_ID"

// WithExampleModel 只修改当前工作台的示例副本，避免改写发布清单或其他请求的模板。
func (d TaskDefinition) WithExampleModel(model string) (TaskDefinition, error) {
	if d.ModelField == "" {
		return d, nil
	}
	input, err := d.modelInput(d.ExampleInput, model)
	if err != nil {
		return TaskDefinition{}, err
	}
	d.ExampleInput = input
	d.TestExamples = slices.Clone(d.TestExamples)
	for i, example := range d.TestExamples {
		input, err := d.modelInput(example.ExampleInput, model)
		if err != nil {
			return TaskDefinition{}, err
		}
		d.TestExamples[i].ExampleInput = input
	}
	return d, nil
}

// modelInput 仅替换声明的模型字段，保留其他 JSON 数字的精度。
func (d TaskDefinition) modelInput(input json.RawMessage, model string) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(input, &fields) != nil || fields[d.ModelField] == nil {
		return nil, fmt.Errorf("算子 %s 的输入示例缺少声明的模型字段", d.ID)
	}
	var original string
	if json.Unmarshal(fields[d.ModelField], &original) != nil || original == "" {
		return nil, fmt.Errorf("算子 %s 的模型示例应为非空字符串", d.ID)
	}
	if model != "" {
		value, err := json.Marshal(model)
		if err != nil {
			return nil, err
		}
		fields[d.ModelField] = value
	}
	return json.Marshal(fields)
}
