// 本文件管理测试状态与安全回执，不返回实际对象位置和上游数据。
package modeltest

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

const (
	// Queued 表示已受理，等待本地调度。
	Queued = "QUEUED"
	// Running 表示已领取或等待恢复。
	Running = "RUNNING"
	// Writing 表示标签已持久化，正在生成并验证结果数据集。
	Writing = "WRITING"
	// Succeeded 表示结果修订已完成校验并提交。
	Succeeded = "SUCCEEDED"
	// Failed 表示当前测试已结束且没有可读结果。
	Failed = "FAILED"
)

// View 只给原操作人安全状态和已提交的输出引用，不暴露实际位置和上游会话。
type View struct {
	ID         string                    `json:"test_id"`
	OperatorID string                    `json:"operator_id"`
	Version    string                    `json:"version"`
	Status     string                    `json:"status"`
	Selection  TestSelection             `json:"selection"`
	Label      string                    `json:"label,omitempty"`
	Failure    *domain.Error             `json:"error,omitempty"`
	Output     *dataset.DatasetReference `json:"output,omitempty"`
}

// TestSelection 恢复原表单用的输入身份，不包含存储位置和原外发确认。
type TestSelection struct {
	// EvidenceSelection 标识原测试的数据集、样本修订和机位。
	dataset.EvidenceSelection
	TargetConnectionID string `json:"target_connection_id"`
}

// Get 只查询原管理员发起的精确版本测试。
func (s *Service) Get(ctx context.Context, id, version, testID string) (View, error) {
	identity, err := Identity(ctx)
	if err != nil {
		return View{}, err
	}
	run, err := s.repository.Get(ctx, identity, id, version, testID)
	if err != nil {
		return View{}, err
	}
	return view(run)
}

// readResult 只解码数据库提交的隔离快照；缺少快照的旧回执不能成为数据源。
func readResult(run entity.ModelTestRun) (dataset.TestRevision, error) {
	var result dataset.TestRevision
	if err := json.Unmarshal(run.Result, &result); err != nil || result.Reference.DatasetID != run.ID || result.Reference.SnapshotID == "" {
		return dataset.TestRevision{}, errors.New("算子测试结果快照无效")
	}
	return result, nil
}

// view 只返回成功回执的输出引用，不返回对象位置或上游原文。
func view(run entity.ModelTestRun) (View, error) {
	result := View{
		ID:         run.ID,
		OperatorID: run.OperatorID,
		Version:    run.Version,
		Status:     run.Status,
		Selection: TestSelection{
			EvidenceSelection:  selectionFor(run),
			TargetConnectionID: run.TargetConnectionID,
		},
		Label: run.Label,
	}
	if run.FailureCode != "" {
		result.Failure = testFailure(run.FailureCode)
		result.Failure.RequestID = run.ID
	}
	if run.Status == Succeeded && len(run.Result) != 0 {
		output, err := readResult(run)
		if err != nil {
			return View{}, err
		}
		result.Output = &output.Reference
	}
	return result, nil
}
