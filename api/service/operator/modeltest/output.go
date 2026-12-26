// 本文件使用已持久化的标签写回隔离结果，写回恢复不连接模型。
package modeltest

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// writeOutput 仅凭持久化标签生成验证产物，重启时不依赖智能体连接。
func (s *Service) writeOutput(ctx context.Context, identity auth.Identity, run entity.ModelTestRun) (*dataset.TestRevision, string) {
	ctx = auth.WithIdentity(ctx, identity)
	if !validLabel(run.Label) {
		return nil, invalidResult
	}
	result, err := s.source(ctx, identity, run.DatasetID)
	if err != nil {
		return nil, failureCode(err, writeFailure)
	}
	request := writeRequest(run)
	output, err := s.data.WriteResult(ctx, request, result)
	if err != nil {
		return nil, failureCode(err, writeFailure)
	}
	if _, err := s.resolve(ctx, run); err != nil {
		return nil, "FORBIDDEN"
	}
	return &output, ""
}

// writeRequest 以本次租约隔离暂存路径；失去租约的 worker 只能留下不可读的孤立对象。
func writeRequest(run entity.ModelTestRun) dataset.TestOutputRequest {
	return dataset.TestOutputRequest{
		TestID:     run.ID,
		Lease:      run.LeaseToken,
		OperatorID: run.OperatorID,
		Version:    run.Version,
		Selection:  selectionFor(run),
		SnapshotID: run.SnapshotID,
		Label:      run.Label,
		Root: kodo.Location{
			ConnectionID: run.TargetConnectionID,
			Bucket:       run.TargetBucket,
			Prefix:       run.TargetPrefix,
		},
	}
}
