// 本文件固定真实算子测试的输入，隔离结果只能通过带权限的服务端回执传入。
package dataset

import (
	"context"
	"errors"
	"slices"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// EvidenceSelection 标识管理员在预览中确认的源修订和一个相机，不包含存储地址。
type EvidenceSelection struct {
	DatasetID string `json:"dataset_id"`
	SampleID  string `json:"sample_id"`
	Revision  string `json:"input_revision"`
	Camera    string `json:"camera_key"`
}

// TestSource 是测试选择器使用的最小投影，不包含存储位置。
type TestSource struct {
	ID   string `json:"dataset_id"`
	Name string `json:"name"`
	Test bool   `json:"isolated"`
}

// TestRevision 是已校验的隔离录制；仅 Reference 可以返回控制台。
type TestRevision struct {
	Reference DatasetReference `json:"reference"`
	Location  kodo.Location    `json:"location"`
	Members   []Sample         `json:"members"`
	Objects   []kodo.Object    `json:"objects"`
}

// DatasetReference 标识可交给下游的完整 LeRobot V3 数据集及其固定修订。
type DatasetReference struct {
	DatasetID    string `json:"dataset_id"`
	SnapshotID   string `json:"snapshot_id"`
	Format       Format `json:"format"`
	EpisodeCount int    `json:"episode_count"`
}

// TestStorage 仅允许读写系统分配的测试结果子目录。
type TestStorage interface {
	// recordingEvidenceReader 支持按固定修订核对并读取测试证据所需的录制对象。
	recordingEvidenceReader
	// ObjectWriter 将测试产物新增到授权隔离目录，不能覆盖已写对象。
	ObjectWriter
	// AuthorizeRead 检查指定范围能否读取位置，不拉取证据正文。
	AuthorizeRead(context.Context, string, kodo.Location) error
}

// OperatorTestData 共享数据集解析器，单独注入隔离写回和读回授权。
type OperatorTestData struct {
	datasets *DatasetService
	isolated TestStorage
	roots    ResultRoots
}

// NewOperatorTestData 绑定普通只读数据集服务与隔离测试存储。
func NewOperatorTestData(datasets *DatasetService, isolated TestStorage, roots ResultRoots) *OperatorTestData {
	return &OperatorTestData{datasets: datasets, isolated: isolated, roots: roots}
}

// Sources 列出格式匹配且授权仍启用的已登记源；没有绑定或完成写回的候选不可用。
func (s *OperatorTestData) Sources(ctx context.Context) ([]TestSource, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return nil, err
	}
	items, err := s.datasets.List(ctx, "", LeRobotV3)
	if err != nil {
		return nil, err
	}
	result := make([]TestSource, 0, len(items))
	for _, item := range items {
		if item.Source != SourceKodo {
			continue
		}
		if err := s.datasets.storage.AuthorizeRead(ctx, identity.ProjectID, item.Location); err != nil {
			var problem *domain.Error
			if errors.As(err, &problem) && problem.Code == "NO_ALLOWED_ROUTE" {
				continue
			}
			return nil, err
		}
		name := item.DisplayName
		if name == "" {
			name = item.Name
		}
		result = append(result, TestSource{ID: item.ID, Name: name})
	}
	return result, nil
}

// CanReadResult 核对当前测试区授权，列出候选时不访问云端媒体。
func (s *OperatorTestData) CanReadResult(ctx context.Context, project string, result TestRevision) error {
	return s.isolated.AuthorizeRead(ctx, project, result.Location)
}

// Preview 检查已登记源或限定范围的测试结果，只公开前 20 条样本。
func (s *OperatorTestData) Preview(ctx context.Context, id string, result *TestRevision) (Preview, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return Preview{}, err
	}
	if result == nil {
		item, err := s.sharedSource(ctx, identity.ProjectID, id)
		if err != nil {
			return Preview{}, err
		}
		return s.datasets.previewRegistered(ctx, identity.ProjectID, item)
	}
	if err := s.verifyResult(ctx, identity.ProjectID, id, result); err != nil {
		return Preview{}, err
	}
	return previewMembers(result.Members, previewSamples), nil
}

// Freeze 固定完整输入快照并验证预览选择；只在回执事务之外访问 Kodo。
func (s *OperatorTestData) Freeze(ctx context.Context, selection EvidenceSelection, result *TestRevision) (string, error) {
	if result != nil {
		_, _, err := s.openInput(ctx, selection, result.Reference.SnapshotID, result)
		return result.Reference.SnapshotID, err
	}
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return "", err
	}
	if _, err := s.sharedSource(ctx, identity.ProjectID, selection.DatasetID); err != nil {
		return "", err
	}
	snapshot, err := s.datasets.Freeze(ctx, selection.DatasetID)
	if err != nil {
		return "", err
	}
	_, err = selectedSample(snapshot.Members, selection)
	return snapshot.ID, err
}

// ReadEvidence 使用固定修订读取确认相机的 JPEG，并重查完整输入对象修订。
func (s *OperatorTestData) ReadEvidence(ctx context.Context, selection EvidenceSelection, snapshotID string, result *TestRevision) (VideoEvidence, error) {
	reader, input, err := s.openInput(ctx, selection, snapshotID, result)
	if err != nil {
		return VideoEvidence{}, err
	}
	trajectory, err := readTrajectory(ctx, reader, input)
	if err != nil {
		return VideoEvidence{}, err
	}
	return readVideoEvidence(ctx, reader, input, trajectory, selection.Camera)
}

// CheckInput 重新核对已固定的对象修订和权限，不重新读取媒体内容。
func (s *OperatorTestData) CheckInput(ctx context.Context, selection EvidenceSelection, snapshotID string, result *TestRevision) error {
	_, _, err := s.openInput(ctx, selection, snapshotID, result)
	return err
}

// openInput 不重新列举最新对象；恢复任务只允许读取受理时的修订。
func (s *OperatorTestData) openInput(ctx context.Context, selection EvidenceSelection, snapshotID string, result *TestRevision) (recordingEvidenceReader, episodeInput, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return nil, episodeInput{}, err
	}
	project := identity.ProjectID
	var reader recordingEvidenceReader = s.datasets.storage
	var location kodo.Location
	var members []Sample
	if result != nil {
		if result.Reference.SnapshotID != snapshotID {
			return nil, episodeInput{}, changedTestInput()
		}
		if err := s.verifyResult(ctx, project, selection.DatasetID, result); err != nil {
			return nil, episodeInput{}, err
		}
		reader = s.isolated
		location = result.Location
		members = result.Members
	} else {
		snapshot, err := s.datasets.repository.Snapshot(ctx, project, snapshotID)
		if err != nil {
			return nil, episodeInput{}, err
		}
		if snapshot.DatasetID != selection.DatasetID || !snapshot.Location.Valid() {
			return nil, episodeInput{}, changedTestInput()
		}
		location = snapshot.Location
		if err := s.datasets.storage.AuthorizeRead(ctx, project, location); err != nil {
			return nil, episodeInput{}, err
		}
		members = snapshot.Members
		if err := s.datasets.verifyMembers(ctx, project, location, members); err != nil {
			return nil, episodeInput{}, err
		}
	}
	sample, err := selectedSample(members, selection)
	return reader, episodeInput{account: project, location: location, sample: sample}, err
}

// sharedSource 禁止预留目标或待绑定记录成为测试输入。
func (s *OperatorTestData) sharedSource(ctx context.Context, project, id string) (Dataset, error) {
	item, err := s.datasets.repository.Dataset(ctx, project, id)
	if err != nil {
		return Dataset{}, err
	}
	if err := item.RequireReadable(); err != nil {
		return Dataset{}, err
	}
	if item.Source != SourceKodo {
		return Dataset{}, domain.Problem("CONFLICT", "dataset_id", "算子测试只读取已登记的共享存储录制")
	}
	if err := requireFormat(item.Format); err != nil {
		return Dataset{}, err
	}
	if err := s.datasets.storage.AuthorizeRead(ctx, project, item.Location); err != nil {
		return Dataset{}, err
	}
	return item, nil
}

// verifyResult 核对已发布测试修订的结构和对象，不能用最新目录代替它。
func (s *OperatorTestData) verifyResult(ctx context.Context, project, id string, result *TestRevision) error {
	ref := result.Reference
	if ref.DatasetID != id || ref.Format != LeRobotV3 || ref.SnapshotID == "" || ref.EpisodeCount != len(result.Members) {
		return changedTestInput()
	}
	if len(result.Objects) == 0 {
		return changedTestInput()
	}
	for _, object := range result.Objects {
		if err := s.isolated.Verify(ctx, project, result.Location, object); err != nil {
			return err
		}
	}
	return nil
}

// selectedSample 检查预览可选范围、样本修订和实际存在的相机。
func selectedSample(members []Sample, selection EvidenceSelection) (Sample, error) {
	index := slices.IndexFunc(members[:min(previewSamples, len(members))], func(sample Sample) bool {
		return sample.ID == selection.SampleID && sample.Revision == selection.Revision
	})
	if index < 0 {
		return Sample{}, changedTestInput()
	}
	sample := members[index]
	if selection.Camera == "" || !slices.ContainsFunc(sample.Episode.Cameras, func(camera CameraSegment) bool {
		return camera.Key == selection.Camera
	}) {
		return Sample{}, domain.Problem("INVALID_INPUT", "camera_key", "请选择该 Episode 中存在的相机")
	}
	return sample, nil
}

// changedTestInput 返回安全的快照冲突提示。
func changedTestInput() error {
	return domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "数据集预览已变化，请重新选择 Episode")
}
