// 本文件将工作流结果登记为可复用的共享数据集，索引固定到录制修订。
package dataset

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// ResultSnapshot 固定 Episode 修订和已有标注；媒体仍使用原授权路径。
type ResultSnapshot struct {
	Location storage.Location `json:"location"`
	Samples  []PreviewSample  `json:"samples"`
}

// Annotation 是步骤写回的可浏览文本。
type Annotation struct {
	ID    string `json:"id"`
	Node  string `json:"node"`
	Field string `json:"field"`
	Text  string `json:"text"`
}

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
	sample.Episode.ActionSegments = segments
	return nil
}

// MaxWorkflowEpisodes 限制首版每次运行接纳的 Episode 数量，不会静默截断。
const MaxWorkflowEpisodes = 100

// CaptureWorkflowInput 固定整个输入；对结果数据集先校验底层录制仍匹配。
func (s *DatasetService) CaptureWorkflowInput(ctx context.Context, id string) (ResultSnapshot, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return ResultSnapshot{}, err
	}
	item, err := s.repository.Dataset(ctx, identity.WorkspaceID, id)
	if err != nil {
		return ResultSnapshot{}, err
	}
	if err := item.requireReadable(); err != nil {
		return ResultSnapshot{}, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	samples, err := s.readRecordingSamples(read, identity.WorkspaceID, item.Location)
	if err != nil {
		return ResultSnapshot{}, err
	}
	if len(samples) == 0 || len(samples) > MaxWorkflowEpisodes {
		return ResultSnapshot{}, domain.Problem("DATASET_LIMIT", "dataset_id", "每次工作流运行需要 1 至 100 条 Episode")
	}
	snapshot := ResultSnapshot{Location: item.Location, Samples: make([]PreviewSample, 0, len(samples))}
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
func (s *DatasetService) VerifyWorkflowInput(ctx context.Context, id string, snapshot ResultSnapshot) error {
	current, err := s.CaptureWorkflowInput(ctx, id)
	if err != nil {
		return err
	}
	if !sameSnapshots(current, snapshot) {
		return previewRevisionChanged()
	}
	return nil
}

// CheckWorkflowBinding 在业务事务内仅检查目录绑定，持有行锁直到提交。
func (s *DatasetService) CheckWorkflowBinding(ctx context.Context, id string, snapshot ResultSnapshot) error {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return err
	}
	return s.repository.CheckWorkflowBinding(ctx, identity.WorkspaceID, id, snapshot.Location)
}

// PublishWorkflowResult 在运行结算事务中登记共享索引与标注。
func (s *DatasetService) PublishWorkflowResult(ctx context.Context, id, name string, snapshot ResultSnapshot) error {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return err
	}
	count := len(snapshot.Samples)
	item := Dataset{ID: id, Name: id, DisplayName: name, Source: SourceKodo, Location: snapshot.Location, Episodes: &count}
	return s.repository.InsertWorkflowResult(ctx, identity.WorkspaceID, item, snapshot)
}

// sameSnapshots 比较有序 Episode 身份及修订，继承的标注不影响录制身份。
func sameSnapshots(a, b ResultSnapshot) bool {
	return a.Location == b.Location && slices.EqualFunc(a.Samples, b.Samples, func(x, y PreviewSample) bool {
		return x.ID == y.ID && x.Revision == y.Revision
	})
}
