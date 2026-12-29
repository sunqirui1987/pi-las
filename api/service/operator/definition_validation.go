// 本文件在迁移和装配时离线检查控制台所需的字段及成对示例，不执行外部调用。
package operator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// validatePresentation 拒绝无法渲染的格式、缺失的演示资源声明和不一致的默认模板。
func (d TaskDefinition) validatePresentation() error {
	switch d.ResultView {
	case "", PrivacyReport, PrecheckReport, QualityReport:
	default:
		return errors.New("未知的结果视图")
	}
	if demo := d.VideoDemo; demo != nil {
		if strings.TrimSpace(demo.Title) == "" || !validDemoURL(demo.Before) || (demo.After != "" && !validDemoURL(demo.After)) {
			return errors.New("演示缺少标题或公开 HTTPS 原片地址")
		}
	}
	if err := d.validateParameters(); err != nil {
		return err
	}
	if err := d.validatePair(d.ExamplePair); err != nil {
		return err
	}
	names := make(map[string]bool, len(d.TestExamples))
	for index, sample := range d.TestExamples {
		name := strings.TrimSpace(sample.Name)
		if name == "" || names[name] {
			return errors.New("模板名称为空或重复")
		}
		names[name] = true
		if sample.ShowVideo && d.VideoDemo == nil {
			return errors.New("视频模板未声明原片")
		}
		if index == 0 && (!bytes.Equal(sample.ExampleInput, d.ExampleInput) || !bytes.Equal(sample.ExampleOutput, d.ExampleOutput)) {
			return errors.New("首个模板须与默认输入输出一致")
		}
		if err := d.validatePair(sample.ExamplePair); err != nil {
			return fmt.Errorf("第 %d 个模板：%w", index+1, err)
		}
	}
	return nil
}

// validDemoURL 只接受静态 HTTPS 原片地址，不允许在公开链接携带凭证或签名查询串。
func validDemoURL(raw string) bool {
	target, err := url.Parse(raw)
	return err == nil && target.Scheme == "https" && target.Hostname() != "" && target.User == nil && target.RawQuery == ""
}

// validateParameters 限定文档字段的名称、类型和可用的前端格式。
func (d TaskDefinition) validateParameters() error {
	if d.InputType != "object" && len(d.Parameters) > 0 {
		return errors.New("仅对象输入可声明参数表")
	}
	fields := make(map[string]bool, len(d.Parameters))
	for _, field := range d.Parameters {
		if strings.TrimSpace(field.Name) == "" || fields[field.Name] {
			return errors.New("参数名为空或重复")
		}
		if strings.TrimSpace(field.Type) == "" || strings.TrimSpace(field.Description) == "" {
			return errors.New("参数缺少类型或说明")
		}
		if field.Format != "" && (field.Format != TOSDirectory || field.Type != "string") {
			return errors.New("参数格式未知或与类型不符")
		}
		fields[field.Name] = true
	}
	if d.ModelField != "" && !fields[d.ModelField] {
		return errors.New("参数表缺少模型字段")
	}
	return nil
}

// validatePair 校验每份原始 JSON 和需要展开的摘要，实际业务规则仍由执行实现检查。
func (d TaskDefinition) validatePair(pair ExamplePair) error {
	if len(pair.ExampleInput) > MaxTaskData || len(pair.ExampleOutput) > MaxTaskData {
		return errors.New("输入或输出示例超过限制")
	}
	if !json.Valid(pair.ExampleInput) || !json.Valid(pair.ExampleOutput) {
		return errors.New("输入与输出须成对提供合法 JSON")
	}
	if !d.MatchesInputType(pair.ExampleInput) {
		return errors.New("输入示例与声明类型不符")
	}
	if len(d.Parameters) > 0 {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(pair.ExampleInput, &fields); err != nil {
			return errors.New("参数示例须为对象")
		}
		for _, field := range d.Parameters {
			if field.Required && fields[field.Name] == nil {
				return fmt.Errorf("示例缺少必填字段 %s", field.Name)
			}
		}
	}
	if d.JSONResultField != "" {
		var fields map[string]json.RawMessage
		var summary string
		if json.Unmarshal(pair.ExampleOutput, &fields) != nil || json.Unmarshal(fields[d.JSONResultField], &summary) != nil || !json.Valid([]byte(summary)) {
			return errors.New("输出示例缺少可展开的 JSON 文本")
		}
	}
	return nil
}
