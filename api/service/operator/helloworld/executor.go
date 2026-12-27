// Package helloworld 验证本地算子能读取完整录制索引并写出可核对的结果。
package helloworld

import (
	"context"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

const (
	// ID 是广场、测试和画布共用的固定标识。
	ID = "hello_world"
	// Version 固定参数及输出报告的格式。
	Version        = "v1"
	defaultMessage = "Hello, world!"
)

// Executor 保留原始录制，使用固定索引生成报告，无需模型或网络。
type Executor struct{}

// NewExecutor 构造独立于平台凭证的本地算子。
func NewExecutor() *Executor {
	return &Executor{}
}

// Definition 声明 LeRobot 端口及可在测试、画布编辑的留言。
func (e *Executor) Definition() operator.Definition {
	return operator.Definition{
		Dependency: operator.NoDependency,
		Public: operator.Version{
			ID: ID, Version: Version, Name: "Hello World", Category: "辅助工具",
			Description: "读取完整 LeRobot V3 数据集，在结果中追加留言和 Episode 统计报告。适合验证工作流和结果写回。",
			Inputs:      map[string]operator.Port{"input": operator.DatasetPort()},
			Outputs:     map[string]operator.Port{"output": operator.DatasetPort()},
			Parameters: map[string]any{
				"type": "object", "additionalProperties": false,
				"properties": map[string]any{
					"message": map[string]any{
						"type": "string", "title": "留言", "default": defaultMessage, "minLength": 1, "maxLength": 120,
					},
				},
			},
		},
	}
}

// parameters 是此算子接受的固定版本参数。
type parameters struct {
	Message string `json:"message"`
}

// report 记录本节点实际读到的快照与 Episode 索引，供核对工作流传递的输入。
type report struct {
	OperatorID      string  `json:"operator_id"`
	OperatorVersion string  `json:"operator_version"`
	InputSnapshot   string  `json:"input_snapshot_id"`
	Message         string  `json:"message"`
	EpisodeCount    int     `json:"episode_count"`
	EpisodeIndices  []int64 `json:"episode_indices"`
}

// ExecuteOperator 按固定快照生成报告并返回完整数据包，发布由框架负责。
func (e *Executor) ExecuteOperator(ctx context.Context, call operator.Call) (dataset.Bundle, error) {
	if err := ctx.Err(); err != nil {
		return dataset.Bundle{}, err
	}
	var input parameters
	if err := json.Unmarshal(call.Config.Parameters, &input); err != nil {
		return dataset.Bundle{}, domain.Problem("INTERNAL_ERROR", "parameters", "固定 Hello World 参数无效")
	}
	if input.Message == "" {
		input.Message = defaultMessage
	}
	indices := make([]int64, 0, len(call.Snapshot.Members))
	for _, member := range call.Snapshot.Members {
		indices = append(indices, member.Episode.Index)
	}
	body, err := json.Marshal(report{
		OperatorID: ID, OperatorVersion: Version, InputSnapshot: call.Snapshot.ID,
		Message: input.Message, EpisodeCount: len(indices), EpisodeIndices: indices,
	})
	if err != nil {
		return dataset.Bundle{}, err
	}
	return call.Input.AppendReport("pilas/reports/hello-world", body)
}
