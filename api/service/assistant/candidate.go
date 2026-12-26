package assistant

// 助手只能构造候选；工作流服务仍负责草稿的并发更新。
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/contracts"
)

// proposal 只接受基于本轮快照的结构化修改。
type proposal struct {
	Revision   int         `json:"base_revision"`
	Operations []operation `json:"operations"`
}

// operation 限制可修改的图字段，不接收执行配置或外部调用地址。
type operation struct {
	Kind  string     `json:"op"`
	Node  *draftNode `json:"node"`
	ID    string     `json:"id"`
	Key   string     `json:"key"`
	Value any        `json:"value"`
	From  string     `json:"from"`
	To    string     `json:"to"`
}

// draftNode 仅允许新增算子版本及其声明参数。
type draftNode struct {
	ID         string         `json:"id"`
	OperatorID string         `json:"operator_id"`
	Version    string         `json:"version"`
	Parameters map[string]any `json:"parameters"`
}

// propose 在独立图副本上执行变更并校验，不写用户草稿。
func (s *Service) propose(ctx context.Context, turn Turn, draft workflow.Draft, data json.RawMessage) (Candidate, string, error) {
	var change proposal
	if !decodeTool(data, &change) || len(change.Operations) == 0 || len(change.Operations) > maxProposalEdits {
		return Candidate{}, "", invalidTool("请提供 1 至 32 项有效操作")
	}
	if change.Revision != turn.Revision {
		return Candidate{}, "", draftConflict()
	}
	graph := workflow.Empty()
	graph.Nodes = append(graph.Nodes, draft.Graph.Nodes...)
	graph.Edges = append(graph.Edges, draft.Graph.Edges...)
	for _, operation := range change.Operations {
		if err := s.applyOperation(ctx, &graph, operation); err != nil {
			return Candidate{}, "", err
		}
	}
	if _, err := workflow.Validate(ctx, graph, s.catalog, false); err != nil {
		return Candidate{}, "", err
	}
	candidate := Candidate{ID: domain.ID("candidate_"), Revision: turn.Revision, State: Preview, Graph: graph}
	summary := fmt.Sprintf("%d 项操作 · %d → %d 个节点 · %d → %d 条连线", len(change.Operations), len(draft.Graph.Nodes), len(graph.Nodes), len(draft.Graph.Edges), len(graph.Edges))
	return candidate, summary, nil
}

// applyOperation 在副本里修改一个节点、字段或边，未声明操作直接拒绝。
func (s *Service) applyOperation(ctx context.Context, graph *workflow.Graph, edit operation) error {
	index := slices.IndexFunc(graph.Nodes, func(node workflow.Node) bool { return node.ID == edit.ID })
	switch edit.Kind {
	case "add_node":
		if edit.Node == nil {
			return invalidTool("缺少待添加节点")
		}
		if err := s.checkToolParameters(ctx, edit.Node.OperatorID, edit.Node.Version, edit.Node.Parameters); err != nil {
			return err
		}
		graph.Nodes = append(graph.Nodes, workflow.Node{ID: edit.Node.ID, OperatorID: edit.Node.OperatorID, Version: edit.Node.Version, Parameters: edit.Node.Parameters})
	case "remove_node":
		if index < 0 {
			return invalidTool("待删除节点不存在")
		}
		graph.Nodes = slices.Delete(graph.Nodes, index, index+1)
		graph.Edges = slices.DeleteFunc(graph.Edges, func(edge workflow.Edge) bool {
			from, _ := workflow.SplitPort(edge.From)
			to, _ := workflow.SplitPort(edge.To)
			return from == edit.ID || to == edit.ID
		})
	case "set_parameter":
		if index < 0 || edit.Key == "" {
			return invalidTool("待编辑节点或参数不存在")
		}
		node := graph.Nodes[index]
		if err := s.checkToolParameters(ctx, node.OperatorID, node.Version, map[string]any{edit.Key: edit.Value}); err != nil {
			return err
		}
		parameters := make(map[string]any, len(node.Parameters)+1)
		maps.Copy(parameters, node.Parameters)
		parameters[edit.Key] = edit.Value
		graph.Nodes[index].Parameters = parameters
	case "connect":
		graph.Edges = append(graph.Edges, workflow.Edge{From: edit.From, To: edit.To})
	case "disconnect":
		index := slices.Index(graph.Edges, workflow.Edge{From: edit.From, To: edit.To})
		if index < 0 {
			return invalidTool("待删除连线不存在")
		}
		graph.Edges = slices.Delete(graph.Edges, index, index+1)
	default:
		return invalidTool("存在不允许的操作")
	}
	return nil
}

// checkToolParameters 只写入声明过的普通字段，不允许模型传入连接、凭证或复杂载荷。
func (s *Service) checkToolParameters(ctx context.Context, id, version string, values map[string]any) error {
	entry, err := s.catalog.Resolve(ctx, id, version)
	if err != nil {
		return err
	}
	properties, _ := entry.Parameters["properties"].(map[string]any)
	for key, value := range values {
		normalized := strings.ToLower(key)
		for _, forbidden := range []string{"url", "uri", "path", "host", "endpoint", "key", "token", "secret", "password", "credential", "header", "connection"} {
			if strings.Contains(normalized, forbidden) {
				return invalidTool("连接、路径和凭证字段须由用户手动配置")
			}
		}
		switch field := value.(type) {
		case string:
			if len(field) > 4000 || unsafeText.MatchString(field) {
				return invalidTool("参数含疑似敏感内容或过长")
			}
		case bool, json.Number, nil:
		default:
			return invalidTool("候选仅能设置简单参数")
		}
		declaration, ok := properties[key]
		if !ok {
			return invalidTool("参数未声明")
		}
		schema, err := contracts.Compile(map[string]any{"type": "object", "properties": map[string]any{key: declaration}})
		if err != nil {
			return err
		}
		if err := schema.Validate(map[string]any{key: value}); err != nil {
			return invalidTool("参数不符合算子声明")
		}
	}
	return nil
}

// Apply 核对候选基准，由仓储在同一事务中保存草稿与应用回执。
func (s *Service) Apply(ctx context.Context, workflowID, candidateID string, revision int) (workflow.Draft, error) {
	scope, err := editScope(ctx, workflowID)
	if err != nil {
		return workflow.Draft{}, err
	}
	if _, err := s.workflows.Draft(ctx, workflowID); err != nil {
		return workflow.Draft{}, err
	}
	result, err := s.repository.Candidate(ctx, scope, candidateID, func(ctx context.Context, candidate Candidate) (Candidate, error) {
		if candidate.Revision != revision {
			return Candidate{}, draftConflict()
		}
		if candidate.State == Applied {
			return candidate, nil
		}
		if candidate.State != Preview {
			return Candidate{}, domain.Problem("CONFLICT", "candidate_id", "候选已失效")
		}
		updated, err := s.workflows.SaveDraft(ctx, workflowID, revision, candidate.Graph)
		if err != nil {
			return Candidate{}, err
		}
		candidate.State = Applied
		candidate.Result = updated
		return candidate, nil
	})
	return result.Result, err
}

// Dismiss 使未应用的候选失效，不改变草稿。
func (s *Service) Dismiss(ctx context.Context, workflowID, candidateID string) error {
	scope, err := editScope(ctx, workflowID)
	if err != nil {
		return err
	}
	if _, err := s.workflows.Draft(ctx, workflowID); err != nil {
		return err
	}
	_, err = s.repository.Candidate(ctx, scope, candidateID, func(_ context.Context, candidate Candidate) (Candidate, error) {
		if candidate.State == Applied {
			return Candidate{}, domain.Problem("CONFLICT", "candidate_id", "候选已应用，请在画布上修改")
		}
		candidate.State = Dismissed
		return candidate, nil
	})
	return err
}

// decodeTool 严格限制外部模型工具参数的形状和大小。
func decodeTool(raw json.RawMessage, value any) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > 32<<10 || raw[0] != '{' {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	return decoder.Decode(value) == nil && errors.Is(decoder.Decode(new(any)), io.EOF)
}

// invalidTool 提供安全的工具输入错误，不包含模型传入的原值。
func invalidTool(message string) error {
	return domain.Problem("INVALID_INPUT", "tool", message)
}
