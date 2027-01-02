// 本文件将工作流结果登记为可复用的共享数据集，索引固定到录制修订。
package dataset

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/directory"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// ResultSnapshot 固定 Episode 修订和已有标注；媒体仍使用原授权路径。
type ResultSnapshot struct {
	ResultRevision string                      `json:"result_revision,omitempty"`
	Sources        map[string]storage.Location `json:"sources,omitempty"`
	Location       storage.Location            `json:"location"`
	Samples        []PreviewSample             `json:"samples"`
}

// WorkflowInput 保存本次运行私有的权限绑定与取片映射，发布时只交付共享部分。
type WorkflowInput struct {
	// ResultSnapshot 含有可发布的固定样本与媒体来源。
	ResultSnapshot
	ResultRoot storage.Location     `json:"result_root,omitzero"`
	Bindings   []InputRevision      `json:"bindings,omitempty"`
	Media      map[int64]MediaInput `json:"media,omitempty"`
}

// Annotation 是步骤写回的可浏览文本。
type Annotation = lerobot.Annotation

// ApplyActionSummary 将已校验的动作摘要应用于结果副本，允许空分段清空此前的轨道。
func (sample *PreviewSample) ApplyActionSummary(text string) error {
	var summary struct {
		Segments json.RawMessage `json:"segments"`
	}
	invalid := domain.Problem("OPERATOR_OUTPUT_INVALID", "segments", "动作分段不符合该 Episode 的时间范围或标注限制")
	if json.Unmarshal([]byte(text), &summary) != nil {
		return invalid
	}
	duration := float64(sample.Episode.Length) / sample.Episode.FPS
	segments, err := lerobot.DecodeActionSegments(summary.Segments, duration)
	if err != nil {
		return invalid
	}
	for _, step := range segments {
		if step.Subtask != "" && lerobot.StartFrame(step.Start, sample.Episode.FPS, sample.Episode.Length) >= lerobot.StartFrame(step.End, sample.Episode.FPS, sample.Episode.Length) {
			return invalid
		}
	}
	sample.TimelineCleared = len(segments) == 0
	sample.Episode.ActionSegments = segments
	return nil
}

// MaxWorkflowEpisodes 限制首版每次运行接纳的 Episode 数量，不会静默截断。
const MaxWorkflowEpisodes = 1000

// CaptureWorkflowInput 固定整个输入；对结果数据集先校验底层录制仍匹配。
func (s *DatasetService) CaptureWorkflowInput(ctx context.Context, id string, pin *DirectoryBinding) (ResultSnapshot, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return ResultSnapshot{}, err
	}
	item, err := s.datasetWithSamples(ctx, identity.WorkspaceID, id)
	if err != nil {
		return ResultSnapshot{}, err
	}
	// 分区必须读取原登记。转换产物以源清单修订为键，原生目录在读取时复核清单。
	if pin != nil {
		if item.Source != SourceKodo || item.IsResult || item.Location.Original() != pin.Location {
			return ResultSnapshot{}, previewRevisionChanged()
		}
		if item.Location.Artifact != "" && item.Location.Artifact != pin.Revision {
			return ResultSnapshot{}, previewRevisionChanged()
		}
	}
	if err := item.requireEpisodes(); err != nil {
		return ResultSnapshot{}, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	if item.Result != nil && len(item.Result.Sources) > 0 {
		if _, err := s.verifySources(read, identity.WorkspaceID, *item.Result, ""); err != nil {
			return ResultSnapshot{}, err
		}
		return *item.Result, nil
	}
	expected := item.Format
	if item.IsResult {
		expected = ""
	}
	samples, err := s.readRecordingSamples(read, identity.WorkspaceID, item.InputLocation(), expected)
	if err != nil {
		return ResultSnapshot{}, err
	}
	if len(samples) == 0 || len(samples) > MaxWorkflowEpisodes {
		return ResultSnapshot{}, domain.Problem("DATASET_LIMIT", "dataset_id", "每次工作流运行需要 1 至 1000 条 Episode")
	}
	// 仅可变的云端原始登记需要检查新帧。固定版本按快照核对修订，导出时再检查实际交付的字节。
	if !item.IsResult && item.Location.Artifact == "" && item.Source == SourceKodo {
		if pin != nil {
			revision, err := directory.VerifyRevision(read, s.storage, identity.WorkspaceID, pin.Location, samples[0].files.objects)
			if err != nil {
				return ResultSnapshot{}, err
			}
			if revision != pin.Revision {
				return ResultSnapshot{}, previewRevisionChanged()
			}
		}
		records := make([]lerobot.Record, len(samples))
		for i := range samples {
			records[i] = samples[i].Record
		}
		if err := lerobot.ValidateFrames(read, samples[0].files, identity.WorkspaceID, item.InputLocation(), records); err != nil {
			return ResultSnapshot{}, err
		}
	}
	snapshot := ResultSnapshot{Location: item.InputLocation(), Samples: make([]PreviewSample, 0, len(samples))}
	for _, sample := range samples {
		snapshot.Samples = append(snapshot.Samples, sample.preview())
	}
	if item.Result != nil {
		if !sameSnapshots(*item.Result, snapshot) {
			return ResultSnapshot{}, previewRevisionChanged()
		}
		return *item.Result, nil
	}
	return snapshot, nil
}

// VerifyWorkflowInput 拒绝在授权撤销、目录换绑或录制更新后生成结果。
func (s *DatasetService) VerifyWorkflowInput(ctx context.Context, bindings []InputRevision) error {
	if len(bindings) == 0 {
		return previewRevisionChanged()
	}
	for _, input := range bindings {
		current, err := s.CaptureWorkflowInput(ctx, input.ID, nil)
		if err != nil {
			return err
		}
		if !input.matches(current) {
			return previewRevisionChanged()
		}
	}
	return nil
}

// CheckWorkflowBinding 在业务事务内按固定顺序复核并锁住本次输入的每一份登记。
func (s *DatasetService) CheckWorkflowBinding(ctx context.Context, bindings []InputRevision) error {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if len(bindings) == 0 {
		return previewRevisionChanged()
	}
	for _, input := range bindings {
		if err := s.repository.CheckWorkflowBinding(ctx, identity.WorkspaceID, input); err != nil {
			return err
		}
	}
	return nil
}

// PublishWorkflowResult 在结算事务内复核成员和结果根，只有清单引用与来源进入工作台。
func (s *DatasetService) PublishWorkflowResult(ctx context.Context, id, name string, prepared PreparedResult) error {
	if err := s.checkPreparedResult(ctx, prepared); err != nil {
		return err
	}
	item := Dataset{
		ID:          id,
		Name:        id,
		DisplayName: name,
		Source:      SourceKodo,
		Format:      leRobotFormat,
		Location:    prepared.location,
		Episodes:    &prepared.count,
	}
	return s.repository.InsertWorkflowResult(ctx, prepared.workspace, item, prepared.index)
}

// sameSnapshots 比较有序 Episode 身份及修订，继承的标注不影响录制身份。
func sameSnapshots(a, b ResultSnapshot) bool {
	return a.Location == b.Location && slices.EqualFunc(a.Samples, b.Samples, func(x, y PreviewSample) bool {
		return x.ID == y.ID && x.Revision == y.Revision
	})
}
