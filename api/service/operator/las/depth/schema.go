// 本文件维护深度估计的工作节点输入和共享结果边界。
package depth

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"strings"
	"unicode"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// workflowSchema 区分单路和有序双路公网媒体，不将临时下载地址提供给工作流。
func workflowSchema() *operator.WorkflowSchema {
	schema := &operator.WorkflowSchema{Version: 2, ExampleTemplate: exampleTemplate}
	for _, item := range []struct{ id, name, kind string }{
		{"monocular", "单目", "string"},
		{"stereo", "分离双目", "array"},
		{"packed", "拼接双目", "string"},
	} {
		camera := []byte(`"stereo"`)
		media := operator.Field{
			Path:       "/video_url",
			Label:      "公网 HTTPS 视频",
			Type:       item.kind,
			PerEpisode: true,
			Required:   true,
		}
		if item.id == "monocular" {
			camera = []byte(`"monocular"`)
		}
		if item.kind == "array" {
			media.Item = "string"
			media.Min = 2
			media.Max = 2
			media.Label = "左、右路视频地址"
		}
		schema.Templates = append(schema.Templates, operator.WorkflowTemplate{
			ID:      item.id,
			Name:    item.name,
			Project: projectResult,
			Inputs: []operator.Field{
				{Path: "/camera_type", Type: "string", Source: "constant", Default: camera},
				media,
				{Path: "/template", Label: "深度模板与标定", Type: "object", Required: true},
			},
			Outputs: []operator.Field{
				{Label: "深度摘要", Type: "object", Semantic: "depth.v1"},
				{Path: "/artifacts", Label: "产物名称", Type: "array", Item: "string", Required: true},
				{Path: "/frame_count", Label: "帧数", Type: "integer"},
			},
		})
	}
	schema.Templates = append(schema.Templates, las.SampleTemplate(schema.Templates[0]))
	return schema
}

// projectResult 只提取产物名称和帧数，拒绝下载地址。
func projectResult(template string, data json.RawMessage) (json.RawMessage, error) {
	invalid := errors.New("报告缺少已声明的结果字段")
	var report struct {
		Count     *int `json:"frame_count"`
		Artifacts []struct {
			Name string `json:"name"`
		} `json:"artifacts"`
	}
	if json.Unmarshal(data, &report) != nil || len(report.Artifacts) == 0 || report.Count != nil && *report.Count <= 0 {
		return nil, invalid
	}
	var names []string
	for _, item := range report.Artifacts {
		// LAS 按分块返回相对路径，标注只保留文件名，拒绝链接和越级路径。
		if !validArtifactName(item.Name) {
			return nil, invalid
		}
		names = append(names, path.Base(item.Name))
	}
	return json.Marshal(struct {
		Count *int     `json:"frame_count,omitempty"`
		Names []string `json:"artifacts"`
	}{report.Count, names})
}

// exampleTemplate 从本算子的独立输入中提取示例所属模板，非法值由发布检查拒绝。
func exampleTemplate(raw json.RawMessage) string {
	var input struct {
		Template string          `json:"camera_type"`
		Video    json.RawMessage `json:"video_url"`
	}
	if json.Unmarshal(raw, &input) != nil {
		return ""
	}
	if input.Template == "stereo" && len(input.Video) > 0 && input.Video[0] == '"' {
		return "packed"
	}
	return input.Template
}

// validArtifactName 确保独立任务与工作流对同一产物名称的判断一致。
func validArtifactName(name string) bool {
	return fs.ValidPath(name) && name != "." && strings.TrimSpace(path.Base(name)) != "" && !strings.ContainsAny(name, `\?:#%`) && !strings.ContainsFunc(name, unicode.IsControl)
}
