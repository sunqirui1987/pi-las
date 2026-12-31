// 本文件复用任务服务的派发和恢复检查点，每次领取只发一个请求。
package las

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// Scenario 由各算子提供媒体策略和输入输出规则，恢复时复用同一个结果校验器。
type Scenario struct {
	ID string
	// SampleInput 仅在后台取得公开样例限时地址后组装请求，不写回任务。
	SampleInput func(string) (json.RawMessage, error)
	// Parse 检查业务输入并提取外发前需要复核的媒体地址。
	Parse func(json.RawMessage) (Sources, error)
	// ValidResult 核对已完成的业务结果，不改变其原文。
	ValidResult func(json.RawMessage) bool
}

// Sources 只包含需要复核的媒体地址。
type Sources struct {
	Addresses []string
}

// Task 用同一份场景规则处理受理、派发和续查。
type Task struct {
	client   *Client
	scenario Scenario
}

// NewTask 将场景校验器绑定到网关注入的 LAS 客户端。
func NewTask(client *Client, scenario Scenario) *Task {
	return &Task{
		client:   client,
		scenario: scenario,
	}
}

// input 先检查整个输入，再按业务规则检查外发来源。
func (t *Task) input(data json.RawMessage) (Sources, error) {
	if !checkData(data, Credentials{}, false) {
		return Sources{}, Invalid("请提供非空字段，移除重复字段及所有 API Key；凭证由管理员配置")
	}
	media, err := t.scenario.Parse(data)
	if err != nil {
		return Sources{}, err
	}
	for _, address := range media.Addresses {
		if _, err := modelconnection.MediaHost(address, false); err != nil {
			return Sources{}, err
		}
	}
	return media, nil
}

// ValidateInput 在受理时执行纯校验，不解析域名或读取凭证。
func (t *Task) ValidateInput(data json.RawMessage) error {
	_, err := t.input(data)
	return err
}

// Submit 在派发前校验公网解析，任务持久化输入保持不变。
func (t *Task) Submit(ctx context.Context, call operator.TaskCall) (operator.Submission, error) {
	if call.SampleVideoURL != "" {
		if err := t.ValidateEpisodeInput(call.Input); err != nil {
			return operator.Submission{}, err
		}
		data, err := t.scenario.SampleInput(call.SampleVideoURL)
		if err != nil {
			return operator.Submission{}, err
		}
		call.Input = data
	}
	media, err := t.input(call.Input)
	if err != nil {
		return operator.Submission{}, err
	}
	keys, err := t.client.connections.Connection(ctx, call.Workspace, call.ConnectionRevision)
	if err != nil {
		return operator.Submission{}, err
	}
	for _, address := range media.Addresses {
		if err := modelconnection.CheckMedia(ctx, t.client.resolver, address, false); err != nil {
			return operator.Submission{}, err
		}
	}
	result, err := t.client.exchange(ctx, keys.APIKey, request{
		OperatorID: t.scenario.ID,
		Version:    "v1",
		Data:       call.Input,
	}, call.BeforeDispatch)
	if err != nil {
		return operator.Submission{}, err
	}
	if !operator.ValidIdentifier(result.Metadata.ID) || !safeText(result.Metadata.ID, keys) {
		return operator.Submission{}, failure("submit", "invalid_receipt", 0, errors.New("未取得有效受理编号"))
	}
	// 即使上游已加速进入运行或终态，也先保存已确认编号，再由 Poll 查询结果。
	return operator.Submission{UpstreamID: result.Metadata.ID}, nil
}

// Poll 只查询原编号，明确失败不重试，临时故障由队列重新安排查询。
func (t *Task) Poll(ctx context.Context, call operator.PollCall) (operator.PollResult, error) {
	if !operator.ValidIdentifier(call.UpstreamID) {
		return operator.PollResult{}, Invalid("上游任务编号无效")
	}
	keys, err := t.client.connections.Connection(ctx, call.Workspace, call.ConnectionRevision)
	if err != nil {
		return operator.PollResult{}, err
	}
	result, err := t.client.exchange(ctx, keys.APIKey, request{
		OperatorID: t.scenario.ID,
		Version:    "v1",
		TaskID:     call.UpstreamID,
	}, nil)
	if err != nil {
		return operator.PollResult{}, err
	}
	meta := result.Metadata
	if meta.ID != call.UpstreamID {
		return operator.PollResult{}, failure("poll", "task_mismatch", 0, invalidOutput())
	}
	switch meta.Status {
	case "ACCEPTED", "PENDING", "RUNNING":
		return operator.PollResult{Pending: true}, nil
	case "TIMEOUT":
		return operator.PollResult{}, failure("poll", "upstream_timeout", 0, domain.Problem("UPSTREAM_TIMEOUT", "", "火山数据湖处理超时"))
	case "EXPIRED", "CANCELLED", "FAILED":
		return operator.PollResult{}, rejection("poll", 0, meta.Code, meta.Status)
	case "COMPLETED":
		if !checkData(result.Data, keys, true) || !t.scenario.ValidResult(result.Data) {
			return operator.PollResult{}, failure("poll", "invalid_output", 0, invalidOutput())
		}
		return operator.PollResult{Output: result.Data}, nil
	default:
		return operator.PollResult{}, failure("poll", "unexpected_status", 0, invalidOutput())
	}
}

// invalidOutput 不将原始供应商正文写入回执。
func invalidOutput() error {
	return domain.Problem("OPERATOR_OUTPUT_INVALID", "data", "火山数据湖返回的任务或结果格式无效")
}
