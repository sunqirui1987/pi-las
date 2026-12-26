// 本文件从一次正式调用已校验的完整数据包派生模型证据，不访问目录服务。
package dataset

import (
	"context"
	"reflect"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// BundleEvidenceReader 绑定固定快照和当次已校验的正文，只读取该内存副本。
type BundleEvidenceReader struct {
	reader *bundleReader
	inputs map[string]episodeInput
}

// NewBundleEvidenceReader 按原快照位置核对数据包的清单与 Episode，无须重写样本身份。
func NewBundleEvidenceReader(ctx context.Context, snapshot Snapshot, bundle Bundle) (*BundleEvidenceReader, error) {
	if snapshot.ID == "" || snapshot.DatasetID == "" || !snapshot.Location.Valid() {
		return nil, domain.Problem("INVALID_DATASET_BUNDLE", "snapshot", "模型输入快照无效")
	}
	files, err := normalizeBundle(bundle)
	if err != nil {
		return nil, err
	}
	reader, err := newBundleReader(snapshot.Location, files, snapshot.Objects)
	if err != nil {
		return nil, err
	}
	members, err := scanEpisodes(ctx, reader, domain.WorkspaceID, snapshot.Location, snapshot.Objects)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(members, snapshot.Members) {
		return nil, revisionConflict()
	}
	inputs := make(map[string]episodeInput, len(members))
	for _, member := range members {
		inputs[member.ID] = episodeInput{account: domain.WorkspaceID, location: snapshot.Location, sample: member}
	}
	return &BundleEvidenceReader{reader: reader, inputs: inputs}, nil
}

// ReadTrajectory 从同一快照的数据包读取指定 Episode 的轨迹。
func (r *BundleEvidenceReader) ReadTrajectory(ctx context.Context, sampleID string) (Trajectory, error) {
	input, ok := r.inputs[sampleID]
	if !ok {
		return Trajectory{}, domain.Problem("NO_READABLE_SAMPLE", "sample_id", "暂存数据中没有指定的 Episode")
	}
	return readTrajectory(ctx, r.reader, input)
}

// ReadVideoEvidence 从同一数据包抽取有限 JPEG，并与已读取轨迹对齐。
func (r *BundleEvidenceReader) ReadVideoEvidence(ctx context.Context, trajectory Trajectory, camera string) (VideoEvidence, error) {
	input, ok := r.inputs[trajectory.Sample.ID]
	if !ok || input.sample.Revision != trajectory.Sample.Revision {
		return VideoEvidence{}, domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "轨迹与暂存 Episode 不一致")
	}
	return readVideoEvidence(ctx, r.reader, input, trajectory, camera)
}
