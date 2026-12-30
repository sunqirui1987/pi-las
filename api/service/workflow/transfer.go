// 本文件定义单条与批量工作流文件，排除运行输入、工作台身份和历史快照。
package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
)

const (
	// MaxDefinitionBytes 与单条创建请求的字节上限相同。
	MaxDefinitionBytes = 128 << 10
	maxTransferCount   = 20
	maxTransferBytes   = 4 << 20
	fileFormat         = "pi-las.workflows"
	fileVersion        = 1
)

// fileDefinition 只允许创建一张新画布，不能携带原工作流编号或修订。
type fileDefinition struct {
	Name  string       `json:"name"`
	Graph graph.Canvas `json:"graph"`
}

// fileBundle 保留每条原文以检查大小、绑定类型和精确数值。
type fileBundle struct {
	Format    string            `json:"format"`
	Version   int               `json:"version"`
	Workflows []json.RawMessage `json:"workflows"`
}

// ExportFile 的内容直接写入本地文件，客户端无需重新编码参数。
type ExportFile struct {
	Content string       `json:"content"`
	Names   []string     `json:"names"`
	Values  []FixedValue `json:"values"`
}

// FixedValue 标明文件将明文包含的手工输入，供下载前检查。
type FixedValue struct {
	Workflow string `json:"workflow"`
	Node     string `json:"node"`
	Target   string `json:"target"`
	Value    string `json:"value"`
}

// Export 从同一次工作台查询按用户选中顺序组装文件，不读取运行或外部连接。
func (s *Service) Export(ctx context.Context, ids []string) (ExportFile, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return ExportFile{}, err
	}
	if len(ids) == 0 || len(ids) > maxTransferCount {
		return ExportFile{}, domain.Problem("INVALID_INPUT", "ids", "请选择 1 至 20 条工作流")
	}
	var rows []entity.WorkflowDefinition
	err = s.db.WithContext(ctx).Select("id", "name", "graph").
		Where("workspace_id = ? AND revision > 0 AND id IN ?", actor.WorkspaceID, ids).Find(&rows).Error
	if err != nil {
		return ExportFile{}, logging.DatabaseError("读取导出工作流", err)
	}
	if len(rows) != len(ids) {
		return ExportFile{}, missingDefinition()
	}
	definitions := make(map[string]entity.WorkflowDefinition, len(rows))
	for _, row := range rows {
		definitions[row.ID] = row
	}
	result := ExportFile{Values: []FixedValue{}}
	bundle := fileBundle{Format: fileFormat, Version: fileVersion}
	for i, id := range ids {
		row := definitions[id]
		item := fileDefinition{Name: row.Name}
		if err := json.Unmarshal(row.Graph, &item.Graph); err != nil {
			return ExportFile{}, logging.Diagnose(err, logging.Failure{Component: "workflow", Operation: "export", Reason: "invalid_graph"})
		}
		result.Names = append(result.Names, row.Name)
		result.collectValues(item)
		// 展示名称由接收方按精确节点版本重新生成。
		for index := range item.Graph.Nodes {
			item.Graph.Nodes[index].Name = ""
		}
		if item.Graph.Nodes == nil {
			item.Graph.Nodes = []graph.Node{}
		}
		if item.Graph.Edges == nil {
			item.Graph.Edges = []graph.Edge{}
		}
		data, err := json.Marshal(item)
		if err != nil {
			return ExportFile{}, err
		}
		if len(data) > MaxDefinitionBytes {
			return ExportFile{}, transferProblem(i, "定义超过 128 KiB，请精简参数后再导出")
		}
		bundle.Workflows = append(bundle.Workflows, data)
	}
	content := bundle.Workflows[0]
	if len(ids) > 1 {
		content, err = json.Marshal(bundle)
		if err != nil {
			return ExportFile{}, err
		}
	}
	result.Content = string(content)
	logging.FromContext(ctx).InfoContext(ctx, "workflow.exported", "workspace_id", actor.WorkspaceID, "actor_id", actor.Subject, "count", len(ids))
	return result, nil
}

// collectValues 只处理用户显式设置的固定参数，不展开动态数据源。
func (f *ExportFile) collectValues(item fileDefinition) {
	for _, node := range item.Graph.Nodes {
		for _, step := range node.Steps {
			for _, b := range step.Bindings {
				if b.Source == "literal" {
					f.Values = append(f.Values, FixedValue{
						Workflow: item.Name,
						Node:     strings.TrimSpace(node.Name + " · " + node.ID),
						Target:   b.Target,
						Value:    string(b.Value),
					})
				}
			}
		}
	}
}

// transferProblem 只回显从 1 开始的文件内序号和受控原因，避免把文件内容写入日志。
func transferProblem(index int, message string) error {
	return domain.Problem("INVALID_INPUT", "files", fmt.Sprintf("第 %d 项%s", index+1, message))
}

// decodeFile 严格限制属性，避免未知字段在跨环境搬运时被静默丢弃。
func decodeFile(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

// unpackFiles 接收多个单条文件或一份带版本的批量文件。原文不经过浮点数转换。
func unpackFiles(files []string) ([]json.RawMessage, error) {
	if len(files) == 0 || len(files) > maxTransferCount {
		return nil, domain.Problem("INVALID_INPUT", "files", "请选择 1 至 20 个文件")
	}
	var items []json.RawMessage
	total := 0
	for i, file := range files {
		total += len(file)
		if total > maxTransferBytes {
			return nil, domain.Problem("INVALID_INPUT", "files", "文件总量超过 4 MiB")
		}
		raw := []byte(file)
		if !utf8.Valid(raw) || !operator.UniqueJSON(raw) {
			return nil, transferProblem(i, "文件的 JSON 无效、嵌套过深或含重复字段")
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return nil, transferProblem(i, "文件必须是 JSON 对象")
		}
		if fields["workflows"] != nil || fields["format"] != nil {
			var bundle fileBundle
			if len(files) != 1 || decodeFile(raw, &bundle) != nil || bundle.Format != fileFormat || bundle.Version != fileVersion {
				return nil, transferProblem(i, "批量文件格式或版本不支持，请单独选择一份有效的批量文件")
			}
			items = bundle.Workflows
		} else {
			items = append(items, raw)
		}
	}
	if len(items) == 0 || len(items) > maxTransferCount {
		return nil, domain.Problem("INVALID_INPUT", "files", "每次可导入 1 至 20 条工作流")
	}
	for i, item := range items {
		if len(item) > MaxDefinitionBytes {
			return nil, transferProblem(i, "定义超过 128 KiB")
		}
	}
	return items, nil
}
