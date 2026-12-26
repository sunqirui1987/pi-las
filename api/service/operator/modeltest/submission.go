// 本文件固定输入快照和结果区，在受理事务内只写已验证的绑定。
package modeltest

import (
	"context"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// DatasetInput 固定管理员确认的输入修订、证据范围和结果区授权。
type DatasetInput struct {
	dataset.EvidenceSelection
	TargetConnectionID string `json:"target_connection_id"`
	ConfirmedExternal  bool   `json:"confirm_external"`
}

// PreparedInput 固定回执事务外已验证的输入和目标，不接收来自浏览器的位置。
type PreparedInput struct {
	Root       kodo.Location
	SnapshotID string
}

// Prepare 固定完整快照和已启用的目标区；不得在 HTTP 回执事务内调用。
func (s *Service) Prepare(ctx context.Context, id, version string, input DatasetInput) (PreparedInput, error) {
	identity, err := Identity(ctx)
	if err != nil {
		return PreparedInput{}, err
	}
	if !input.ConfirmedExternal || input.DatasetID == "" || input.SampleID == "" || input.Revision == "" || input.Camera == "" || input.TargetConnectionID == "" {
		return PreparedInput{}, domain.Problem("INVALID_INPUT", "dataset_id", "请选择数据集、Episode、相机和结果区，并确认发送抽样画面到七牛")
	}
	if _, err := s.invocation(ctx, identity, id, version); err != nil {
		return PreparedInput{}, err
	}
	root, err := s.data.OutputRoot(ctx, identity.ProjectID, input.TargetConnectionID, false)
	if err != nil {
		return PreparedInput{}, err
	}
	if len(root.Prefix) > 650 {
		return PreparedInput{}, domain.Problem("INVALID_INPUT", "target_connection_id", "结果区目录过长，无法分配隔离测试目录")
	}
	source, err := s.source(ctx, identity, input.DatasetID)
	if err != nil {
		return PreparedInput{}, err
	}
	snapshot, err := s.data.Freeze(ctx, input.EvidenceSelection, source)
	return PreparedInput{Root: root, SnapshotID: snapshot}, err
}

// SubmitDataset 持久化已验证的绑定，不在回执事务内访问外部存储。
func (s *Service) SubmitDataset(ctx context.Context, id, version string, input DatasetInput, prepared PreparedInput) (View, error) {
	identity, err := Identity(ctx)
	if err != nil {
		return View{}, err
	}
	root, err := s.data.OutputRoot(ctx, identity.ProjectID, input.TargetConnectionID, true)
	if err != nil {
		return View{}, err
	}
	if root != prepared.Root || prepared.SnapshotID == "" {
		return View{}, domain.Problem("CONFLICT", "target_connection_id", "结果区或输入修订已变化，请重新选择")
	}
	run := entity.ModelTestRun{
		Project:            identity.ProjectID,
		ID:                 domain.ID("mt_"),
		OperatorID:         id,
		Version:            version,
		CreatedBy:          identity.Subject,
		Status:             Queued,
		Phase:              Pending,
		DatasetID:          input.DatasetID,
		SampleID:           input.SampleID,
		InputRevision:      input.Revision,
		CameraKey:          input.Camera,
		SnapshotID:         prepared.SnapshotID,
		TargetConnectionID: root.ConnectionID,
		TargetBucket:       root.Bucket,
		TargetPrefix:       root.Prefix,
		CreatedAt:          time.Now().UTC(),
	}
	if err := s.repository.Enqueue(ctx, run); err != nil {
		return View{}, err
	}
	return view(run)
}
