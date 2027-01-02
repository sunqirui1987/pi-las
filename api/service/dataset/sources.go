// 本文件区分当前输出序号、原录制身份以及运行取片使用的授权数据集。
package dataset

import (
	"context"
	"maps"
	"slices"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// Origin 用于定位一个数据集内的原始 Episode，不向浏览器返回存储路径。
type Origin struct {
	DatasetID string `json:"dataset_id"`
	SourceKey string `json:"source_key"`
	Episode   int64  `json:"episode"`
}

// MediaInput 记录执行时有权读取该片段的输入登记，不包含结果内的来源键。
type MediaInput struct {
	DatasetID string `json:"dataset_id"`
	Episode   int64  `json:"episode"`
}

// InputRevision 只冻结本次输入的有序修订，不复制各路完整标注。
type InputRevision struct {
	ResultRevision string `json:"result_revision,omitempty"`
	ID             string
	Location       storage.Location
	Revisions      []string
}

// FreezeInput 固定原目录与对象修订。每个修订都已包含目录和原始 Episode 身份。
func FreezeInput(id string, snapshot ResultSnapshot) InputRevision {
	ref := InputRevision{ID: id, Location: snapshot.Location, ResultRevision: snapshot.ResultRevision}
	for _, sample := range snapshot.Samples {
		ref.Revisions = append(ref.Revisions, sample.Revision)
	}
	return ref
}

// matches 发布和外发前按相同顺序检查所有来源，防止换绑和追加录制。
func (ref InputRevision) matches(current ResultSnapshot) bool {
	return ref.ResultRevision == current.ResultRevision && ref.Location == current.Location && slices.Equal(ref.Revisions, FreezeInput(ref.ID, current).Revisions)
}

// authorizeResult 每次预览和校对统计都重验全部原目录，不使用第一路的授权代替其他路。
func (s *DatasetService) authorizeResult(ctx context.Context, workspace string, snapshot ResultSnapshot) error {
	if len(snapshot.Sources) == 0 {
		if id, ok := snapshot.Location.CaptureDataset(); ok {
			_, err := s.recordings.SharedFiles(ctx, workspace, id)
			return err
		}
		return s.storage.AuthorizeRead(ctx, workspace, snapshot.Location.Original())
	}
	_, err := s.verifySources(ctx, workspace, snapshot, "")
	return err
}

// sourceSamples 拆回原始索引，导出及复核共用同一份来源顺序。
func (snapshot ResultSnapshot) sourceSamples(id string) []PreviewSample {
	if id == "" {
		return snapshot.Samples
	}
	var samples []PreviewSample
	for _, sample := range snapshot.Samples {
		if sample.Origin != nil && sample.Origin.SourceKey == id {
			sample.Episode.Index = sample.Origin.Episode
			sample.Origin = nil
			samples = append(samples, sample)
		}
	}
	return samples
}

// verifySources 逐目录核对全部原始录制，仅保留取片目标的读取结果，避免二次解码或同时常驻全部媒体。
func (s *DatasetService) verifySources(ctx context.Context, workspace string, snapshot ResultSnapshot, selected string) ([]recordingSample, error) {
	var target []recordingSample
	total := 0
	for _, id := range slices.Sorted(maps.Keys(snapshot.Sources)) {
		samples := snapshot.sourceSamples(id)
		records, err := s.readRecordingSamples(ctx, workspace, snapshot.Sources[id], "")
		if err != nil {
			return nil, err
		}
		if len(samples) == 0 || len(records) != len(samples) {
			return nil, previewRevisionChanged()
		}
		for i, record := range records {
			if record.ID != samples[i].ID || record.Revision != samples[i].Revision || record.Episode.Index != samples[i].Episode.Index {
				return nil, previewRevisionChanged()
			}
		}
		if id == selected {
			target = records
		}
		total += len(samples)
	}
	if total != len(snapshot.Samples) {
		return nil, previewRevisionChanged()
	}
	return target, nil
}
