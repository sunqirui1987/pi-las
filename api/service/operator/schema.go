// 本文件定义代码发布的有序字段契约。执行依赖、身份和媒体正文不进入字段值。
package operator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// WorkflowSchema 非空表示允许生成工作节点。模板通过稳定键选择，显示名不参与执行。
type WorkflowSchema struct {
	// ExampleTemplate 根据独立输入示例选择工作流模板，单模板无需提供。
	ExampleTemplate func(json.RawMessage) string `json:"-"`
	Version         int                          `json:"version"`
	Templates       []WorkflowTemplate           `json:"templates"`
}

// WorkflowTemplate 定义组装输入、允许选择的结果字段和投影方式。
type WorkflowTemplate struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Inputs  []Field `json:"inputs"`
	Outputs []Field `json:"outputs"`
	// Project 只从已成功的原始回执提取可共享的业务结果。
	Project func(template string, data json.RawMessage) (json.RawMessage, error) `json:"-"`
}

// Field 通过 JSON Pointer 描述可选的结构化字段，根路径为空。长度按字符或数组元素计。
type Field struct {
	Path     string          `json:"path"`
	Label    string          `json:"label"`
	Type     string          `json:"type"`
	Semantic string          `json:"semantic,omitempty"`
	Required bool            `json:"required,omitempty"`
	Nullable bool            `json:"nullable,omitempty"`
	Default  json.RawMessage `json:"default,omitempty"`
	Source   string          `json:"source,omitempty"`
	Select   string          `json:"select,omitempty"`
	Enum     []string        `json:"enum,omitempty"`
	Item     string          `json:"item,omitempty"`
	Min      int             `json:"min,omitempty"`
	Max      int             `json:"max,omitempty"`
	// Validate 在字段可用时独立检查本算子的业务约束，不能依赖其他输入。
	Validate func(json.RawMessage) error `json:"-"`
	// Accepts 声明允许通过专用转换消费的上游语义修订。
	Accepts string `json:"accepts,omitempty"`
	// PerEpisode 要求批量运行时从当前条目获取值，禁止整批复用固定样本。
	PerEpisode bool `json:"per_episode,omitempty"`
	// Convert 仅执行无副作用的业务转换，禁止自行访问媒体或发起网络请求。
	Convert func(json.RawMessage) (json.RawMessage, error) `json:"-"`
}

// Template 返回固定模板。无模板选择时仅允许唯一模板。
func (s *WorkflowSchema) Template(id string) (WorkflowTemplate, bool) {
	if s != nil {
		for _, t := range s.Templates {
			if t.ID == id || id == "" && len(s.Templates) == 1 {
				return t, true
			}
		}
	}
	return WorkflowTemplate{}, false
}

// LookupField 只允许选择声明过的字段，不推测原始回执内其他路径。
func LookupField(fields []Field, path string) (Field, bool) {
	for _, f := range fields {
		if f.Path == path {
			return f, true
		}
	}
	return Field{}, false
}

// Check 验证字段自身边界，复杂时序、标定和业务对象继续交给场景校验器。
func (f Field) Check(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if !json.Valid(raw) {
		return false
	}
	if bytes.Equal(raw, []byte("null")) {
		return f.Nullable || f.Type == "null"
	}
	if !(TaskDefinition{TaskInput: TaskInput{InputType: f.Type}}).MatchesInputType(raw) {
		return false
	}
	length := 0
	switch f.Type {
	case "string":
		var v string
		if json.Unmarshal(raw, &v) != nil || strings.ContainsRune(v, 0) || len(f.Enum) > 0 && !slices.Contains(f.Enum, v) {
			return false
		}
		length = utf8.RuneCountInString(v)
	case "array":
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return false
		}
		length = len(items)
		if f.Item != "" {
			for _, item := range items {
				if !(Field{Type: f.Item}).Check(item) {
					return false
				}
			}
		}
	}
	if length < f.Min || f.Max > 0 && length > f.Max {
		return false
	}
	return f.Validate == nil || f.Validate(raw) == nil
}

// UniqueJSON 拒绝重名键和过深嵌套，避免保存为 JSONB 时改变取值。
func UniqueJSON(raw []byte) bool {
	return UniqueJSONWithKeys(raw, nil)
}

// UniqueJSONWithKeys 在检测重复键的同一遍扫描中应用调用方的字段名约束。
func UniqueJSONWithKeys(raw []byte, allow func(string) bool) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !readValue(d, 0, allow) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

// readValue 使用流式令牌逐个核对对象键，数字保持原文。
func readValue(d *json.Decoder, depth int, allow func(string) bool) bool {
	v, err := d.Token()
	if err != nil {
		return false
	}
	delim, ok := v.(json.Delim)
	if !ok {
		return true
	}
	if depth >= 64 {
		return false
	}
	seen := make(map[string]bool)
	for d.More() {
		if delim == '{' {
			key, err := d.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] || (allow != nil && !allow(name)) {
				return false
			}
			seen[name] = true
		}
		if !readValue(d, depth+1, allow) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

// validKind 限定 JSON 标量和容器类型。
func validKind(kind string) bool {
	switch kind {
	case "string", "boolean", "object", "array", "integer", "number", "null":
		return true
	}
	return false
}

// validateSchema 检查发布时可静态证明的字段、默认值、模板和投影错误。
func (d TaskDefinition) validateSchema() error {
	s := d.Workflow
	if s == nil {
		return nil
	}
	if s.Version < 1 || len(s.Templates) == 0 {
		return errors.New("工作流需声明版本和模板")
	}
	mediaConnection := d.Dependency.Connection == ModelConnection || d.Dependency.Connection == LASConnection
	if d.UsesClip() && (!mediaConnection || d.InputType != "object" || d.ExternalData == "") {
		return errors.New("片段模板必须声明模型或 LAS 依赖及外发内容")
	}
	seen := make(map[string]bool)
	for _, t := range s.Templates {
		if !ValidIdentifier(t.ID) || seen[t.ID] || len(t.Inputs) == 0 || len(t.Outputs) == 0 || t.Outputs[0].Path != "" {
			return fmt.Errorf("工作流模板缺失或重复 %s", t.ID)
		}
		seen[t.ID] = true
		if err := t.validatePaths(d.InputType); err != nil {
			return fmt.Errorf("模板 %s：%w", t.ID, err)
		}
		for _, fields := range [][]Field{t.Inputs, t.Outputs} {
			paths := make(map[string]bool)
			for _, f := range fields {
				if paths[f.Path] || !f.validDeclaration() {
					return fmt.Errorf("模板 %s 字段无效 %s", t.ID, f.Path)
				}
				if (f.Accepts == "") != (f.Convert == nil) {
					return fmt.Errorf("模板 %s 的转换与来源语义不匹配", t.ID)
				}
				paths[f.Path] = true
				switch f.Source {
				case "", "camera", "episode", "default_model", "constant":
				default:
					return fmt.Errorf("模板 %s 未知来源 %s", t.ID, f.Source)
				}
				missingConstant := f.Source == "constant" && len(f.Default) == 0
				invalidDefault := len(f.Default) > 0 && (!UniqueJSON(f.Default) || !f.Check(f.Default))
				if missingConstant || invalidDefault {
					return fmt.Errorf("模板 %s 默认值无效 %s", t.ID, f.Path)
				}
			}
		}
	}
	return nil
}

// ValidPath 限定 JSON Pointer 的层级和转义，空路径表示根值。
func ValidPath(path string) bool {
	if path == "" {
		return true
	}
	if len(path) > 512 || path[0] != '/' || strings.Count(path, "/") > 16 {
		return false
	}
	for i := 0; i < len(path); i++ {
		if path[i] == '~' {
			i++
			if i == len(path) || path[i] != '0' && path[i] != '1' {
				return false
			}
		}
	}
	return true
}

// UsesClip 任何使用受控机位的模板都需要执行器实现内部片段校验。
func (d TaskDefinition) UsesClip() bool {
	if d.Workflow == nil {
		return false
	}
	for _, t := range d.Workflow.Templates {
		if _, found := LookupField(t.Inputs, "/video"); found {
			return true
		}
	}
	return false
}

// validatePaths 先确保所有模板在不绑定用户值时仍能确定唯一组装方式。
func (t WorkflowTemplate) validatePaths(root string) error {
	for i, f := range t.Inputs {
		invalidRoot := f.Path == "" && (len(t.Inputs) != 1 || f.Type != root)
		if invalidRoot || f.Path != "" && root != "object" {
			return errors.New("目标路径与输入根类型不匹配")
		}
		if (f.Source == "camera") != (f.Type == "video") || (f.Path == "/video") != (f.Type == "video") {
			return errors.New("内部视频需要显式声明机位通道")
		}
		if !ValidPath(f.Select) || f.Select != "" && f.Source != "episode" {
			return errors.New("默认索引路径无效")
		}
		for _, prior := range t.Inputs[:i] {
			if strings.HasPrefix(prior.Path, f.Path+"/") || strings.HasPrefix(f.Path, prior.Path+"/") {
				return errors.New("不能同时绑定父子字段")
			}
		}
	}
	for _, f := range t.Outputs {
		if f.Type == "video" || f.Source != "" || f.Convert != nil || f.Validate != nil {
			return errors.New("不能把媒体通道或输入来源作为输出")
		}
	}
	return nil
}

// validDeclaration 拒绝不能在运行时落实的类型、枚举和长度约束。
func (f Field) validDeclaration() bool {
	if !ValidPath(f.Path) || !validKind(f.Type) && f.Type != "video" {
		return false
	}
	if f.Item != "" && (f.Type != "array" || !validKind(f.Item)) {
		return false
	}
	if len(f.Enum) > 0 && f.Type != "string" {
		return false
	}
	if f.Min != 0 || f.Max != 0 {
		if f.Type != "array" && f.Type != "string" {
			return false
		}
		return f.Min >= 0 && (f.Max == 0 || f.Max >= f.Min)
	}
	return true
}
