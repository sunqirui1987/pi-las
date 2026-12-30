// 本文件对照 Go 发布清单与在线目录，并将演示输入绑定到获准七牛样片。
package acceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/annotationquality"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/depth"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/precheck"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	nodebuiltin "github.com/sunqirui1987/pi-las/api/service/worknode/builtin"
)

const (
	objects = "embodied_object_recognition"
	actions = "embodied_action_timeline"
	sop     = "embodied_sop_timeline"
)

// catalog 保存待执行的全部模板和当前发布版本的节点。
type catalog struct {
	tasks  []operatortask.TaskSubmit
	nodes  []worknode.Detail
	inputs map[string]string
}

// catalog 按游标遍历，拒绝缺项、重复项或与本地发布不匹配的网关。
func (s *suite) catalog(ctx context.Context) (catalog, error) {
	result := catalog{inputs: make(map[string]string)}
	ids, err := builtin.IDs()
	if err != nil {
		return result, errors.New("发布清单无效")
	}
	pending := make(map[string]bool)
	for _, id := range ids {
		pending[id] = true
	}
	cursor := ""
	for {
		var page struct {
			Items []operator.TaskSummary `json:"items"`
			Next  string                 `json:"next_cursor"`
		}
		if err := s.request(ctx, "GET", "operators?cursor="+url.QueryEscape(cursor), nil, &page, 200); err != nil {
			return result, err
		}
		for _, item := range page.Items {
			if !pending[item.ID] {
				return result, errors.New("网关算子重复或与本地发布不一致")
			}
			delete(pending, item.ID)
			var def operatortask.TaskDetail
			if err := s.request(ctx, "GET", "operators/"+item.ID, nil, &def, 200); err != nil {
				return result, err
			}
			if def.ID != item.ID {
				return result, errors.New("算子详情与目录不一致")
			}
			// 网关没有默认模型时，复用算子声明填入本次指定的模型，不回写已有配置。
			if def.ExampleModelField != "" {
				def.ModelField = def.ExampleModelField
				def.TaskDefinition, err = def.WithExampleModel(s.cfg.Model.Default)
				if err != nil {
					return result, errors.New("无法填入视频模型")
				}
			}
			examples := def.TestExamples
			if len(examples) == 0 {
				examples = []operator.TestExample{{ExamplePair: def.ExamplePair}}
			}
			for i, example := range examples {
				data, err := s.input(def.ID, example.ExampleInput)
				if err != nil {
					return result, fmt.Errorf("%s %w", def.ID, err)
				}
				if i == 0 {
					result.inputs[def.ID] = string(data)
				}
				result.tasks = append(result.tasks, operatortask.TaskSubmit{
					TaskRef:         operatortask.TaskRef{OperatorID: def.ID},
					Data:            data,
					ConfirmExternal: def.ExternalData != "",
				})
			}
		}
		if page.Next == "" {
			break
		}
		if page.Next <= cursor {
			return result, errors.New("算子分页游标未推进")
		}
		cursor = page.Next
	}
	if len(pending) > 0 || len(result.tasks) == 0 {
		return result, errors.New("目录缺少已发布算子")
	}
	var nodes struct {
		Items []worknode.Summary `json:"items"`
	}
	if err := s.request(ctx, "GET", "work-nodes", nil, &nodes, 200); err != nil {
		return result, err
	}
	expected := make(map[string]int)
	for _, id := range ids {
		expected["system:"+id] = 1
	}
	for _, def := range nodebuiltin.Definitions() {
		expected[def.ID] = max(expected[def.ID], def.Version)
	}
	for _, node := range nodes.Items {
		if !node.Ready || node.Version <= 0 || expected[node.ID] != node.Version {
			return result, errors.New("工作节点未就绪、重复或版本不符")
		}
		delete(expected, node.ID)
		var detail worknode.Detail
		path := fmt.Sprintf("work-nodes/%s?version=%d", node.ID, node.Version)
		if err := s.request(ctx, "GET", path, nil, &detail, 200); err != nil {
			return result, err
		}
		if !detail.Ready || detail.Ref != node.Ref || len(detail.Spec.Steps) == 0 || len(detail.Fields) != len(detail.Spec.Steps) {
			return result, errors.New("工作节点详情不完整")
		}
		result.nodes = append(result.nodes, detail)
	}
	if len(expected) > 0 {
		return result, errors.New("工作节点目录缺项")
	}
	return result, nil
}

// input 只替换已知示例的媒体和模型字段，原模板中的标注与参数保持不变。
func (s *suite) input(id string, raw json.RawMessage) (json.RawMessage, error) {
	var media struct {
		URL    string `json:"video_url"`
		Assets []struct {
			URI string `json:"uri"`
		} `json:"assets"`
		Inputs json.RawMessage `json:"inputs"`
	}
	if json.Unmarshal(raw, &media) != nil {
		return nil, errors.New("无效算子示例")
	}
	switch id {
	case objects, actions, sop:
		return replaceURL(raw, media.URL, s.cfg.Video)
	case annotationquality.ID:
		if len(media.Assets) == 1 {
			return replaceURL(raw, media.Assets[0].URI, s.cfg.QualityVideo)
		}
		return raw, nil
	case precheck.ID:
		var videos []struct {
			URI string `json:"video_uri"`
		}
		if json.Unmarshal(media.Inputs, &videos) != nil || len(videos) != 1 {
			return nil, errors.New("预检样片不明确")
		}
		return replaceURL(raw, videos[0].URI, s.cfg.Video)
	case depth.ID:
		// 按实际验收视频处理全片，省略示例的固定帧区间。
		var input struct {
			Camera   string `json:"camera_type"`
			URL      string `json:"video_url"`
			Template struct {
				ID string `json:"id"`
			} `json:"template"`
		}
		input.Camera = "monocular"
		input.URL = s.cfg.Video
		input.Template.ID = "depth"
		return json.Marshal(input)
	}
	return nil, errors.New("缺少经确认的七牛输入适配")
}

// replaceURL 仅替换完整的 JSON 字符串值，拒绝残留的演示地址。
func replaceURL(raw json.RawMessage, old, next string) (json.RawMessage, error) {
	before, err := json.Marshal(old)
	if err != nil || old == "" || !strings.Contains(string(raw), string(before)) {
		return nil, errors.New("无法定位模板媒体")
	}
	after, err := json.Marshal(next)
	if err != nil {
		return nil, errors.New("媒体地址编码失败")
	}
	return json.RawMessage(strings.ReplaceAll(string(raw), string(before), string(after))), nil
}
