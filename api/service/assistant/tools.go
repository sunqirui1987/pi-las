package assistant

// 本地工具把草稿和目录投影为最小结构，绝不返回实际参数值。
import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/assistant/managedagents"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// toolOperator 仅暴露标识、端口和参数名，不发送任意 Schema 描述、默认值或样本。
type toolOperator struct {
	ID         string                   `json:"operator_id"`
	Version    string                   `json:"version"`
	Inputs     map[string]operator.Port `json:"inputs"`
	Outputs    map[string]operator.Port `json:"outputs"`
	Parameters []string                 `json:"parameters"`
}

// toolContext 提供图结构、选区和固定修订。
type toolContext struct {
	Revision  int             `json:"base_revision"`
	Nodes     []workflow.Node `json:"nodes"`
	Edges     []workflow.Edge `json:"edges"`
	Selection []string        `json:"selection"`
}

// toolResult 把允许的工具返回编码为文本；拒绝模型指定任何身份和资源范围。
func (s *Service) toolResult(ctx context.Context, turn Turn, draft workflow.Draft, input TurnInput, call managedagents.Event) (managedagents.Event, error) {
	var result any
	var err error
	switch call.Name {
	case getContextTool:
		if !decodeTool(call.Input, &struct{}{}) {
			err = invalidTool("get_context 只接受空对象")
			break
		}
		result = safeContext(draft, input.Selection)
	case listOperatorsTool:
		result, err = s.listOperators(ctx, call.Input)
	case proposeChangesTool:
		var candidate Candidate
		var summary string
		candidate, summary, err = s.propose(ctx, turn, draft, call.Input)
		if err == nil {
			preview := Event{Kind: "preview", CandidateID: candidate.ID, Revision: candidate.Revision, Text: summary}
			if err := s.repository.Append(ctx, turn, preview, &candidate); err != nil {
				return managedagents.Event{}, err
			}
			result = map[string]string{"candidate_id": candidate.ID, "state": Preview, "summary": summary}
		}
	default:
		err = invalidTool("未启用此工具")
	}
	if err != nil {
		description := "本地工具未能处理请求"
		var problem *domain.Error
		if errors.As(err, &problem) && !unsafeText.MatchString(problem.Message) {
			description = problem.Message
		}
		event := message("user.custom_tool_result", description)
		event.ToolID = call.ID
		event.IsError = true
		return event, nil
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return managedagents.Event{}, err
	}
	event := message("user.custom_tool_result", string(payload))
	event.ToolID = call.ID
	return event, nil
}

// safeContext 复制脱敏图结构，不外发参数、字段映射和执行策略。
func safeContext(draft workflow.Draft, selection []string) toolContext {
	result := toolContext{Revision: draft.Revision, Nodes: []workflow.Node{}, Edges: []workflow.Edge{}, Selection: []string{}}
	for _, node := range draft.Graph.Nodes {
		if unsafeText.MatchString(node.ID) || unsafeText.MatchString(node.OperatorID) || unsafeText.MatchString(node.Version) {
			continue
		}
		result.Nodes = append(result.Nodes, workflow.Node{ID: node.ID, OperatorID: node.OperatorID, Version: node.Version})
		if slices.Contains(selection, node.ID) {
			result.Selection = append(result.Selection, node.ID)
		}
	}
	for _, edge := range draft.Graph.Edges {
		if !unsafeText.MatchString(edge.From) && !unsafeText.MatchString(edge.To) {
			result.Edges = append(result.Edges, edge)
		}
	}
	return result
}

// listOperators 返回当前账号有权使用的公开结构，限制返回数量和字段。
func (s *Service) listOperators(ctx context.Context, raw json.RawMessage) ([]toolOperator, error) {
	var filter struct {
		Query    string `json:"query"`
		PortType string `json:"port_type"`
	}
	if !decodeTool(raw, &filter) || len(filter.Query) > 100 || len(filter.PortType) > 100 {
		return nil, invalidTool("请提供有效的查询条件")
	}
	versions, err := s.catalog.WorkflowNodes(ctx, filter.Query, "")
	if err != nil {
		return nil, err
	}
	items := make([]toolOperator, 0)
	for _, version := range versions {
		if len(items) == 32 {
			break
		}
		if version.Availability != "AVAILABLE" || unsafeText.MatchString(version.ID) || unsafeText.MatchString(version.Version) {
			continue
		}
		item := toolOperator{ID: version.ID, Version: version.Version, Inputs: safePorts(version.Inputs), Outputs: safePorts(version.Outputs), Parameters: []string{}}
		if !matchesPort(item, filter.PortType) {
			continue
		}
		properties, _ := version.Parameters["properties"].(map[string]any)
		for key := range properties {
			if !unsafeText.MatchString(key) {
				item.Parameters = append(item.Parameters, key)
			}
		}
		slices.Sort(item.Parameters)
		items = append(items, item)
	}
	return items, nil
}

// safePorts 移除包含可疑字段的公开端口，不影响画布本地目录。
func safePorts(ports map[string]operator.Port) map[string]operator.Port {
	result := make(map[string]operator.Port)
	for name, port := range ports {
		if !unsafeText.MatchString(strings.Join([]string{name, port.DataType, port.Unit, strings.Join(port.Fields, " ")}, " ")) {
			result[name] = port
		}
	}
	return result
}

// matchesPort 允许按明确的输入或输出数据类型筛选。
func matchesPort(item toolOperator, filter string) bool {
	if filter == "" {
		return true
	}
	for _, ports := range []map[string]operator.Port{item.Inputs, item.Outputs} {
		for _, port := range ports {
			if port.DataType == filter {
				return true
			}
		}
	}
	return false
}
