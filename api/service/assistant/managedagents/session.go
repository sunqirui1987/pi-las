package managedagents

// 会话适配只覆盖能力和指令，不修改远端智能体或环境。
import (
	"context"
	"errors"
	"strconv"

	"github.com/anthropics/anthropic-sdk-go"
)

// Tool 描述由调用方执行的自定义工具；Schema 只用于声明，不代表授权。
type Tool struct {
	Name        string
	Description string
	Properties  map[string]any
	Required    []string
}

// Create 固定 Native 智能体版本，为独立会话替换指令和工具，清除继承的 MCP 与技能。
func (c *Client) Create(ctx context.Context, system string, tools []Tool) (string, error) {
	if err := c.checkAgent(ctx); err != nil {
		return "", err
	}
	overrides := make([]anthropic.BetaManagedAgentsAgentWithOverridesParamsToolUnion, 0, len(tools))
	for _, tool := range tools {
		overrides = append(overrides, anthropic.BetaManagedAgentsAgentWithOverridesParamsToolUnion{
			OfCustom: &anthropic.BetaManagedAgentsCustomToolParams{
				Type:        anthropic.BetaManagedAgentsCustomToolParamsTypeCustom,
				Name:        tool.Name,
				Description: tool.Description,
				InputSchema: anthropic.BetaManagedAgentsCustomToolInputSchemaParam{
					Properties:  tool.Properties,
					Required:    tool.Required,
					ExtraFields: map[string]any{"additionalProperties": false},
				},
			},
		})
	}
	params := anthropic.BetaSessionNewParams{
		Agent: anthropic.BetaSessionNewParamsAgentUnion{
			OfBetaManagedAgentsAgentWithOverridess: &anthropic.BetaManagedAgentsAgentWithOverridesParams{
				Type:       anthropic.BetaManagedAgentsAgentWithOverridesParamsTypeAgentWithOverrides,
				ID:         c.config.AgentID,
				Version:    anthropic.Int(int64(c.config.Version)),
				System:     anthropic.String(system),
				Tools:      overrides,
				MCPServers: []anthropic.BetaManagedAgentsURLMCPServerParams{},
				Skills:     []anthropic.BetaManagedAgentsSkillParamsUnion{},
			},
		},
		EnvironmentID: c.config.EnvironmentID,
	}
	result, err := c.sdk.Beta.Sessions.New(ctx, params)
	if err != nil || result == nil {
		return "", errors.New("七牛未接受会话创建请求")
	}
	if !identifier.MatchString(result.ID) {
		return "", errors.New("七牛未返回有效的会话标识")
	}
	return result.ID, nil
}

// checkAgent 读取七牛扩展字段；CLI 运行时保留原生工具，不能用于画布助手。
func (c *Client) checkAgent(ctx context.Context) error {
	if !identifier.MatchString(c.config.AgentID) || c.config.Version < 1 || !identifier.MatchString(c.config.EnvironmentID) {
		return errors.New("七牛智能体版本或环境配置无效")
	}
	var agent struct {
		ID             string   `json:"id"`
		Version        int      `json:"version"`
		Runtime        string   `json:"runtime"`
		CallableAgents []string `json:"callable_agents"`
	}
	path := "v1/agents/" + c.config.AgentID + "?version=" + strconv.Itoa(c.config.Version)
	if err := c.sdk.Get(ctx, path, nil, &agent); err != nil {
		return errors.New("无法读取七牛智能体的固定版本")
	}
	if agent.ID != c.config.AgentID || agent.Version != c.config.Version || agent.Runtime != "native" || len(agent.CallableAgents) != 0 {
		return errors.New("画布助手仅支持已固定版本、未配置子智能体的 Native 智能体")
	}
	return nil
}
