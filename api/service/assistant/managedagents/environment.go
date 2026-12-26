// 本文件创建限制出站网络的云环境模板；实际沙箱由每次会话单独启动。
package managedagents

import (
	"context"
	"errors"
	"time"
)

// environmentPolicy 明确禁用 MCP 和额外主机，不依赖七牛默认网络策略。
type environmentPolicy struct {
	Type            string   `json:"type"`
	AllowedHosts    []string `json:"allowed_hosts"`
	AllowMCPServers *bool    `json:"allow_mcp_servers"`
}

// environmentConfig 指定独立云端沙箱类型及受限网络。
type environmentConfig struct {
	Type       string            `json:"type"`
	Networking environmentPolicy `json:"networking"`
}

// environmentSpec 指定远端模板的标识和权限，不包含客户数据。
type environmentSpec struct {
	Name   string            `json:"name"`
	Config environmentConfig `json:"config"`
}

// CreateEnvironment 创建并校验云端环境模板，不自动重试可能已生效的请求。
func (c *Client) CreateEnvironment(ctx context.Context, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	allowMCP := false
	spec := environmentSpec{
		Name:   name,
		Config: environmentConfig{Type: "cloud", Networking: environmentPolicy{Type: "limited", AllowedHosts: []string{}, AllowMCPServers: &allowMCP}},
	}
	var result struct {
		ID     string            `json:"id"`
		Config environmentConfig `json:"config"`
	}
	if err := c.sdk.Post(ctx, "v1/environments", spec, &result); err != nil {
		var rejected *responseStatus
		if errors.As(err, &rejected) && agentRequestRejected(rejected.code) {
			return "", ErrAgentRejected
		}
		return "", errors.New("无法确认七牛云环境创建结果")
	}
	policy := result.Config.Networking
	if !identifier.MatchString(result.ID) || result.Config.Type != "cloud" || policy.Type != "limited" || len(policy.AllowedHosts) != 0 || policy.AllowMCPServers == nil || *policy.AllowMCPServers {
		return "", errors.New("七牛未返回匹配的受限云环境")
	}
	return result.ID, nil
}
