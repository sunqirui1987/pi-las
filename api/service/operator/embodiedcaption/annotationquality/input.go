// 本文件在受理和执行时用同一套规则解析标注及检查范围，不读取连接或媒体。
package annotationquality

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// input 将视频资产与业务参数分离，禁止客户端指定服务地址和密钥。
type input struct {
	ModelName string `json:"model_name"`
	Template  string `json:"template_name"`
	Assets    []struct {
		ID   string `json:"asset_id"`
		Kind string `json:"kind"`
		URI  string `json:"uri"`
	} `json:"assets"`
	Inputs json.RawMessage `json:"inputs"`
}

// videoInput 的格式决定如何读取标注，模板决定检查内容。
type videoInput struct {
	Video      string          `json:"video_asset_id"`
	Format     string          `json:"annotation_format"`
	Annotation json.RawMessage `json:"annotation"`
	Rule       string          `json:"audit_rule"`
	Options    struct {
		Checks []string        `json:"check_items"`
		Labels map[string]bool `json:"annotation_label_map"`
		Mode   string          `json:"review_mode"`
	} `json:"options"`
}

// plan 只将审核必要的规范化字段交给模型，链接单独通过视频通道传递。
type plan struct {
	ModelName string        `json:"-"`
	Template  string        `json:"template_name"`
	URL       string        `json:"-"`
	FPS       float64       `json:"-"`
	Rule      string        `json:"audit_rule,omitempty"`
	Goal      string        `json:"task_description,omitempty"`
	Claim     *bool         `json:"claimed_success,omitempty"`
	Checks    []string      `json:"check_items,omitempty"`
	Segments  []Segment     `json:"segments,omitempty"`
	Batch     *batchSummary `json:"batch_report,omitempty"`
	Pose      *poseSummary  `json:"hand_pose_summary,omitempty"`
}

// invalid 仅返回固定提示，不回显标注、签名或模型正文。
func invalid(message string) error {
	return domain.Problem("INVALID_INPUT", "data", message)
}

// decode 严格限制模板参数；标注本身按明确的字段白名单提取。
func decode(raw json.RawMessage, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(dst) != nil {
		return invalid("参数类型或字段不符合质检模板，请勿传入密钥、服务地址或输出目录")
	}
	return nil
}

// validFields 拒绝重复字段和凭证，避免解析歧义和密钥进入回执。模板字段省略与显式 null 严格区分。
func validFields(d *json.Decoder) bool {
	token, err := d.Token()
	if err != nil {
		return false
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token != nil
	}
	fields := map[string]bool{}
	for d.More() {
		if delim == '{' {
			key, err := d.Token()
			name, ok := key.(string)
			name = strings.ToLower(strings.TrimSpace(name))
			canonical := strings.ReplaceAll(strings.ReplaceAll(name, "_", ""), "-", "")
			if err != nil || !ok || fields[name] || strings.HasSuffix(canonical, "apikey") || canonical == "authorization" {
				return false
			}
			fields[name] = true
		}
		if !validFields(d) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

// prepare 生成实际执行计划，内联统计模板不允许夹带视频或清单地址。
func prepare(raw json.RawMessage) (*plan, error) {
	return prepareMedia(raw, false)
}

// prepareMedia 受控片段由父任务提供，仅独立调用允许传入视频资产。
func prepareMedia(raw json.RawMessage, clip bool) (*plan, error) {
	if len(raw) > operator.MaxTaskData || !json.Valid(raw) || !validFields(json.NewDecoder(bytes.NewReader(raw))) {
		return nil, invalid("请检查 JSON，移除重复字段和凭证")
	}
	var req input
	if err := decode(raw, &req); err != nil {
		return nil, err
	}
	model, err := embodiedcaption.ModelName(req.ModelName)
	if err != nil {
		return nil, err
	}
	p := &plan{Template: req.Template, ModelName: model}
	if req.Template == batchTemplate || req.Template == poseTemplate {
		if clip || len(req.Assets) != 0 {
			return nil, invalid("数据检查使用内联 batch.results 或 frames，请先将清单转换为结构化数据")
		}
		if req.Template == batchTemplate {
			return p, p.prepareBatch(req.Inputs)
		}
		return p, p.preparePose(req.Inputs)
	}
	var video videoInput
	video.Video = "video"
	if err := decode(req.Inputs, &video); err != nil {
		return nil, err
	}
	if clip {
		if len(req.Assets) != 0 || video.Video != "video" {
			return nil, invalid("工作流只允许本条机位")
		}
	} else {
		if len(req.Assets) != 1 || req.Assets[0].Kind != "video" || strings.TrimSpace(video.Video) == "" || req.Assets[0].ID != video.Video {
			return nil, invalid("视频模板须且只能引用一项 kind=video 的资产")
		}
		p.URL = req.Assets[0].URI
		if _, err := modelconnection.MediaHost(p.URL, false); err != nil {
			return nil, err
		}
	}
	p.Rule = strings.TrimSpace(video.Rule)
	if utf8.RuneCountInString(video.Rule) > 5000 {
		return nil, invalid("audit_rule 最长 5000 个字符")
	}
	switch video.Options.Mode {
	case "", "balanced":
		p.FPS = 2
	case "fast":
		p.FPS = 1
	case "strict":
		p.FPS = 4
	default:
		return nil, invalid("review_mode 仅支持 fast、balanced、strict")
	}
	if err := p.setChecks(video.Options.Checks); err != nil {
		return nil, err
	}
	return p, p.parseAnnotation(video)
}

// setChecks 按模板限制允许的检查项，指定列表时仅检查选中的规则。
func (p *plan) setChecks(checks []string) error {
	var allowed []string
	switch p.Template {
	case videoTemplate:
		allowed = []string{"annotation_integrity", "task_goal_consistency", "scene_consistency", "main_object_consistency", "video_annotation_alignment"}
	case segmentTemplate:
		allowed = []string{"annotation_integrity", "action_correctness", "object_correctness", "tool_correctness", "agent_correctness", "state_correctness", "completion_correctness", "description_coverage"}
	case timelineTemplate:
		allowed = []string{"annotation_integrity", "boundary_start", "boundary_end", "missing_split", "extra_split", "overlap_or_gap", "contiguous_timeline"}
	default:
		return invalid("不支持的质检模板")
	}
	if len(checks) == 0 {
		p.Checks = allowed
		return nil
	}
	for _, name := range checks {
		if !slices.Contains(allowed, name) || slices.Contains(p.Checks, name) {
			return invalid("check_items 含重复或与模板不匹配的项目")
		}
		p.Checks = append(p.Checks, name)
	}
	return nil
}
