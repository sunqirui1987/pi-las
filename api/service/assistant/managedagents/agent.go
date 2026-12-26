// 本文件创建无工具的 Native Agent 配置，不建立会话。
package managedagents

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// agentSpec 是外发给七牛的算子配置，不含工作流样本或权限。
type agentSpec struct {
	Name    string      `json:"name"`
	Runtime string      `json:"runtime"`
	Model   agentModel  `json:"model"`
	System  string      `json:"system"`
	Tools   [0]struct{} `json:"tools"`
}

// agentModel 表示七牛接受的 Modelink 模型引用。
type agentModel struct {
	ID string `json:"id"`
}

// CreatedAgent 表示七牛返回的不可变版本。
type CreatedAgent struct {
	ID      string     `json:"id"`
	Version int        `json:"version"`
	Runtime string     `json:"runtime"`
	Model   agentModel `json:"model"`
}

// ErrAgentRejected 表示七牛明确拒绝了创建，版本可修正后重试。
var ErrAgentRejected = errors.New("七牛拒绝创建智能体")

// CreateAgent 创建一个固定模型的 Native Agent，拒绝不完整或不匹配的响应。
func (c *Client) CreateAgent(ctx context.Context, name, modelID, prompt string) (CreatedAgent, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	spec := agentSpec{
		Name: name, Runtime: "native", Model: agentModel{ID: modelID}, System: prompt,
	}
	var result CreatedAgent
	if err := c.sdk.Post(ctx, "v1/agents", spec, &result); err != nil {
		var rejected *responseStatus
		if errors.As(err, &rejected) && agentRequestRejected(rejected.code) {
			return CreatedAgent{}, ErrAgentRejected
		}
		return CreatedAgent{}, errors.New("无法确认七牛智能体创建结果")
	}
	if !identifier.MatchString(result.ID) || result.Version < 1 || result.Runtime != "native" || result.Model.ID != modelID {
		return CreatedAgent{}, errors.New("七牛未返回匹配的智能体版本及模型")
	}
	return result, nil
}

// agentRequestRejected 仅接受明确的请求或授权拒绝，其他状态仍视为结果未知。
func agentRequestRejected(status int) bool {
	switch status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity:
		return true
	default:
		return false
	}
}
