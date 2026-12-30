// 本文件复用网关的节点构造和输出投影，在发布登记前离线检查算子。
package worknode

import (
	"fmt"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
	"github.com/sunqirui1987/pi-las/api/service/worknode/result"
)

// CheckRelease 在迁移前复用网关的纯契约、示例、节点校验，不访问运行时连接。
func CheckRelease(entries []operator.Registration) ([]string, error) {
	if _, err := operator.NewTaskCatalog(nil, entries...); err != nil {
		return nil, err
	}
	defs := make([]operator.TaskDefinition, 0, len(entries))
	for _, entry := range entries {
		defs = append(defs, entry.Definition)
	}
	if _, err := NewService(nil, defs); err != nil {
		return nil, err
	}
	return operator.PublishedIDs(defs)
}

// checkOperator 逐个检查工作流模板及示例，发布时不访问模型或录制。
func checkOperator(def operator.TaskDefinition) error {
	if _, err := operator.PublishedIDs([]operator.TaskDefinition{def}); err != nil {
		return err
	}
	switch def.EpisodeMapping.WindowKind {
	case "":
	case "actions", "objects", "sop":
		if !def.EpisodeVideo || (def.EpisodeMapping.WindowKind == "actions") != def.EpisodeMapping.ActionSegments {
			return fmt.Errorf("算子 %s 的视频合并声明与契约不一致", def.ID)
		}
	default:
		return fmt.Errorf("算子 %s 的视频合并规则未知", def.ID)
	}
	if def.EpisodeMapping.Output != "" && !binding.ValidField(def.EpisodeMapping.Output) {
		return fmt.Errorf("算子 %s 的默认输出键无效", def.ID)
	}
	mapping := operatortask.EpisodeCall{
		Mapping:     def.EpisodeMapping,
		ResultField: def.JSONResultField,
	}
	pairs := []operator.ExamplePair{def.ExamplePair}
	for _, example := range def.TestExamples {
		pairs = append(pairs, example.ExamplePair)
	}
	for _, pair := range pairs {
		var name string
		if def.Workflow.ExampleTemplate != nil {
			name = def.Workflow.ExampleTemplate(pair.ExampleInput)
		}
		template, ok := def.Workflow.Template(name)
		if !ok || len(template.Outputs) == 0 {
			return fmt.Errorf("算子 %s 缺少对应的输出声明", def.ID)
		}
		mapping.Output = template.Outputs[0]
		mapping.Template = template.ID
		_, err := result.Project(template, mapping, pair.ExampleOutput)
		if err != nil {
			return fmt.Errorf("算子 %s 的输出示例无法写入 Episode：%w", def.ID, err)
		}
	}
	return nil
}
