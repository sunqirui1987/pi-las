// 本文件从在线工作节点构建验收画布，全流程实际执行并核对七牛导出。
package acceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// flowCase 保存待创建画布和应当逐条出现的输出。
type flowCase struct {
	change   workflow.Change
	expected map[string]string
}

// flows 覆盖各算子节点和显式跨卡片传值。
func (s *suite) flows(plan catalog) ([]flowCase, error) {
	var cases []flowCase
	single := make(map[string]worknode.Detail)
	for _, node := range plan.nodes {
		item, err := s.chain(node.ID, node)
		if err != nil {
			return nil, err
		}
		cases = append(cases, item)
		single[node.ID] = node
	}
	pair, err := s.chain("物品 → 动作", single["system:"+objects], single["system:"+actions])
	if err != nil {
		return nil, err
	}
	cases = append(cases, pair)
	multi, err := s.chain("物品 → 动作 → SOP", single["system:"+objects], single["system:"+actions], single["system:"+sop])
	if err != nil {
		return nil, err
	}
	return append(cases, multi), nil
}

// chain 用画布连线和同条上游输出串联算子。
func (s *suite) chain(name string, nodes ...worknode.Detail) (flowCase, error) {
	item := flowCase{expected: make(map[string]string)}
	item.change.Name = "自动验收 " + name
	canvas := &item.change.Graph
	before := graph.InputNode
	field := ""
	for i, detail := range nodes {
		if len(detail.Spec.Steps) != 1 {
			return item, errors.New("缺少串联所需的工作节点")
		}
		node := graph.Node{
			ID:  fmt.Sprintf("step%d", i+1),
			Ref: detail.Ref,
			X:   float64((i + 1) * 310),
			Y:   180,
		}
		step := detail.Spec.Steps[0]
		selected := binding.Step{Key: step.Key}
		switch step.OperatorID {
		case "las_video_depth", "las_embodied_precheck":
			// 录制索引给每条样本单独提供已授权的业务来源。不得用同一个独立示例代替整批媒体。
			target := "/inputs"
			if step.OperatorID == "las_video_depth" {
				target = "/video_url"
				selected.Template = "monocular"
				selected.Bindings = append(selected.Bindings, binding.Input{Target: "/template", Source: "literal", Value: []byte(`{"id":"depth"}`)})
			}
			selected.Bindings = append(selected.Bindings, binding.Input{Target: target, Source: "annotation", AnnotationID: "las_media", Path: target})
		default:
			if step.OperatorID == "embodied_annotation_quality_check" {
				selected.Template = "video_annotation"
				selected.Bindings = append(selected.Bindings, binding.Input{Target: "/inputs/audit_rule", Source: "literal", Value: []byte(`"核对本条操作"`)})
			}
			if s.cfg.Camera != "" {
				selected.Bindings = append(selected.Bindings, binding.Input{Target: "/video", Source: "camera", Camera: s.cfg.Camera})
			}
			model, err := json.Marshal(s.cfg.Model.Default)
			if err != nil {
				return item, err
			}
			selected.Bindings = append(selected.Bindings, binding.Input{Target: "/model_name", Source: "literal", Value: model})
			if step.OperatorID == sop {
				selected.Bindings = append(selected.Bindings, binding.Input{Target: "/candidates", Source: "literal", Value: []byte(`["抓取物品","移动物品","放下物品"]`)})
			}
			if i > 0 {
				target := "/query"
				if step.OperatorID == actions {
					target = "/prompt_context"
				}
				selected.Bindings = append(selected.Bindings, binding.Input{Target: target, Source: "upstream", NodeID: before, Output: field})
			}
		}
		node.Steps = append(node.Steps, selected)
		item.expected[node.ID+"/"+step.Output] = step.OperatorID
		field = step.Output
		canvas.Nodes = append(canvas.Nodes, node)
		canvas.Edges = append(canvas.Edges, graph.Edge{From: before, To: node.ID})
		before = node.ID
	}
	canvas.Edges = append(canvas.Edges, graph.Edge{From: before, To: graph.OutputNode})
	return item, nil
}

// workflow 只运行本轮创建的画布和修订，保留回执、结果和定义以便排查。
func (s *suite) workflow(parent context.Context, item flowCase, id string, samples []dataset.PreviewSample, target storage.Location) error {
	ctx, cancel := context.WithTimeout(parent, 24*time.Hour)
	defer cancel()
	var flow workflow.Detail
	if err := s.request(ctx, "POST", "workflows", item.change, &flow, 201); err != nil {
		return fmt.Errorf("创建画布 %w", err)
	}
	if !operator.ValidIdentifier(flow.ID) || flow.Revision <= 0 {
		return errors.New("工作流定义回执无效")
	}
	path := "workflows/" + flow.ID + "/runs"
	input := flowrun.Request{Revision: flow.Revision, DatasetID: id, Mode: graph.ModeAll}
	var accepted flowrun.View
	if err := s.request(ctx, "POST", path, input, &accepted, 202); err != nil {
		return fmt.Errorf("受理 %w", err)
	}
	if !operator.ValidIdentifier(accepted.ID) {
		return errors.New("运行编号无效")
	}
	fmt.Fprint(s.log, accepted.ID, " ")
	for {
		if err := s.wait(ctx); err != nil {
			return err
		}
		var run flowrun.View
		if err := s.request(ctx, "GET", path+"/"+accepted.ID, nil, &run, 200); err != nil {
			return fmt.Errorf("查询 %w", err)
		}
		if run.ID != accepted.ID || run.Revision != input.Revision || run.InputID != id {
			return errors.New("运行回执与提交不一致")
		}
		switch run.Status {
		case "PENDING", "RUNNING":
			continue
		case "COMPLETED":
			if !operator.ValidIdentifier(run.ResultID) || run.ResultID == id {
				return errors.New("未生成独立结果数据集")
			}
			result, err := s.preview(ctx, run.ResultID)
			if err != nil {
				return fmt.Errorf("读取发布结果 %w", err)
			}
			if err := item.verify(run, samples, result); err != nil {
				return err
			}
			fmt.Fprint(s.log, run.ResultID, " ")
			return s.export(ctx, run.ResultID, target)
		default:
			for _, step := range run.Steps {
				if step.Status == "FAILED" {
					return fmt.Errorf("Episode %d 第 %d 步 %s", step.Episode, step.Position, diagnostic(step.Code))
				}
			}
			return fmt.Errorf("运行失败 %s", diagnostic(run.Code))
		}
	}
}

// preview 读取所有页并验证总条数，避免只验收第一页。
func (s *suite) preview(ctx context.Context, id string) ([]dataset.PreviewSample, error) {
	if !operator.ValidIdentifier(id) {
		return nil, errors.New("数据集编号无效")
	}
	var samples []dataset.PreviewSample
	total := 0
	for page := 1; page == 1 || len(samples) < total; page++ {
		var data dataset.Preview
		path := fmt.Sprintf("datasets/%s/preview?page=%d", id, page)
		if err := s.request(ctx, "GET", path, nil, &data, 200); err != nil {
			return nil, err
		}
		if page == 1 {
			total = data.Total
		}
		if data.Page != page || data.Total != total || total > dataset.MaxWorkflowEpisodes || len(data.Samples) == 0 || len(samples)+len(data.Samples) > total {
			return nil, errors.New("录制为空、超限或分页不一致")
		}
		samples = append(samples, data.Samples...)
	}
	return samples, nil
}

// verify 只将最后一个时间窗的合并结果与发布标注比较，每个预期字段应恰好出现一次。
func (item flowCase) verify(run flowrun.View, source, result []dataset.PreviewSample) error {
	if len(source) != len(result) {
		return errors.New("发布条数与录制不符")
	}
	outputs := make(map[int64]map[string]string)
	for _, step := range run.Steps {
		if step.Status != "COMPLETED" || step.Output == nil || step.Reused {
			return fmt.Errorf("第 %d 步缺少本次执行结果", step.Position)
		}
		if step.Partial {
			continue
		}
		key := step.NodeID + "/" + step.Output.Field
		if item.expected[key] != step.OperatorID || step.Output.Text == "" {
			return errors.New("步骤输出字段不匹配")
		}
		if outputs[step.Episode] == nil {
			outputs[step.Episode] = make(map[string]string)
		}
		if outputs[step.Episode][key] != "" {
			return errors.New("重复的步骤结果")
		}
		outputs[step.Episode][key] = step.Output.Text
	}
	for i, sample := range result {
		index := sample.Episode.Index
		if index != source[i].Episode.Index || sample.Revision != source[i].Revision || len(outputs[index]) != len(item.expected) {
			return fmt.Errorf("Episode %d 修订或步骤数不一致", index)
		}
		for _, a := range sample.Annotations {
			key, ok := strings.CutPrefix(a.ID, run.ID+"/")
			if !ok {
				continue
			}
			if item.expected[key] != a.OperatorID || outputs[index][key] != a.Text || a.Text == "" {
				return fmt.Errorf("Episode %d 标注与回执不符", index)
			}
			delete(outputs[index], key)
		}
		if len(outputs[index]) != 0 {
			return fmt.Errorf("Episode %d 缺少发布标注", index)
		}
		delete(outputs, index)
	}
	if len(outputs) > 0 {
		return errors.New("回执存在未知录制")
	}
	return nil
}

// export 由网关按不可变结果编号写入七牛并核验文件，客户端检查交付范围。
func (s *suite) export(ctx context.Context, id string, target storage.Location) error {
	input := struct {
		ID string `json:"connection_id"`
	}{ID: target.ConnectionID}
	var receipt dataset.ExportReceipt
	if err := s.request(ctx, "PUT", "datasets/"+id+"/export", input, &receipt, 200); err != nil {
		return fmt.Errorf("导出七牛 %w", err)
	}
	if receipt.Files <= 0 || receipt.Bytes <= 0 || receipt.Bucket != target.Bucket || receipt.Prefix != target.Prefix+id+"/" {
		return errors.New("导出回执与目标不符")
	}
	fmt.Fprintf(s.log, "导出 %d 个文件 ", receipt.Files)
	return nil
}
