// 本文件用官方 SDK 重建隔离测试录制，回读成功后向调用方交付待发布的修订。
package dataset

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

const testManifestPath = "pilas/lineage.v1.json"
const testByteLimit = 256 << 20

// TestOutputRequest 绑定系统已分配的测试编号、固定输入和获准结果区。
type TestOutputRequest struct {
	TestID     string
	Lease      string
	Root       kodo.Location
	OperatorID string
	Version    string
	Selection  EvidenceSelection
	SnapshotID string
	Label      string
}

// testLineage 版本化记录筛选范围和标签，不包含对象地址、凭证或上游原文。
type testLineage struct {
	Version        int              `json:"schema_version"`
	Source         DatasetReference `json:"source"`
	Target         DatasetReference `json:"target"`
	OperatorID     string           `json:"operator_id"`
	OperatorVer    string           `json:"operator_version"`
	SourceSample   string           `json:"source_sample_id"`
	SampleRevision string           `json:"source_sample_revision"`
	SourceEpisode  int64            `json:"source_episode_index"`
	TargetEpisode  int64            `json:"target_episode_index"`
	EvidenceCamera string           `json:"evidence_camera"`
	Label          string           `json:"label"`
}

// OutputRoot 固定管理员选择的可写结果区；不从源路径推导写权限。
func (s *OperatorTestData) OutputRoot(ctx context.Context, project, id string, lock bool) (kodo.Location, error) {
	return s.roots.ResultLocation(ctx, project, id, lock)
}

// CheckWrite 核对固定授权及独立前缀，禁止恢复时切换到其他结果区。
func (s *OperatorTestData) CheckWrite(ctx context.Context, project string, request TestOutputRequest) (kodo.Location, error) {
	root, err := s.OutputRoot(ctx, project, request.Root.ConnectionID, false)
	if err != nil {
		return kodo.Location{}, err
	}
	location := root
	location.Prefix += kodo.TestDirectory + request.TestID + "/" + request.Lease + "/"
	if request.Root != root || !kodo.IsTestLocation(root, location) || len(location.Prefix) > 760 {
		return kodo.Location{}, kodo.NoReadRoute()
	}
	return location, s.isolated.AuthorizeRead(ctx, project, location)
}

// WriteResult 只暂存当前租约的对象。对象逐个回读且 SDK、索引均验证后，才允许数据库结算。
func (s *OperatorTestData) WriteResult(ctx context.Context, request TestOutputRequest, source *TestRevision) (TestRevision, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return TestRevision{}, err
	}
	project := identity.ProjectID
	location, err := s.CheckWrite(ctx, project, request)
	if err != nil {
		return TestRevision{}, err
	}
	reader, input, err := s.openInput(ctx, request.Selection, request.SnapshotID, source)
	if err != nil {
		return TestRevision{}, err
	}
	root, err := os.MkdirTemp("", "pilas-operator-test-")
	if err != nil {
		return TestRevision{}, err
	}
	defer os.RemoveAll(root)
	if err := stageTestInput(ctx, root, reader, input); err != nil {
		return TestRevision{}, err
	}
	if err := runReleaseTool(ctx, root, nil, "operator-test"); err != nil {
		return TestRevision{}, err
	}
	ref := DatasetReference{DatasetID: request.TestID, SnapshotID: domain.ID("snap_"), Format: LeRobotV3, EpisodeCount: 1}
	manifest := testLineage{
		Version: 1, Target: ref, OperatorID: request.OperatorID, OperatorVer: request.Version,
		Source:       DatasetReference{DatasetID: request.Selection.DatasetID, SnapshotID: request.SnapshotID, Format: LeRobotV3},
		SourceSample: input.sample.ID, SampleRevision: input.sample.Revision, SourceEpisode: input.sample.Episode.Index,
		EvidenceCamera: request.Selection.Camera, Label: request.Label,
	}
	if source == nil {
		fixed, err := s.datasets.repository.Snapshot(ctx, project, request.SnapshotID)
		if err != nil {
			return TestRevision{}, err
		}
		manifest.Source.EpisodeCount = len(fixed.Members)
	} else {
		manifest.Source.EpisodeCount = source.Reference.EpisodeCount
	}
	objects, err := s.uploadTestFiles(ctx, root, project, location)
	if err != nil {
		return TestRevision{}, err
	}
	members, err := scanEpisodes(ctx, s.isolated, project, location, objects)
	if err != nil {
		return TestRevision{}, err
	}
	if len(members) != 1 || !matchesTestEpisode(members[0].Episode, input.sample.Episode) {
		return TestRevision{}, invalidDataset("隔离结果与选中的 Episode 不一致")
	}
	if _, _, err := s.openInput(ctx, request.Selection, request.SnapshotID, source); err != nil {
		return TestRevision{}, err
	}
	body, err := json.Marshal(manifest)
	if err != nil {
		return TestRevision{}, err
	}
	lineage, err := s.putTestFile(ctx, project, location, testManifestPath, body)
	if err != nil {
		return TestRevision{}, err
	}
	result := TestRevision{Reference: ref, Location: location, Members: members, Objects: append(objects, lineage)}
	if err := s.verifyResult(ctx, project, request.TestID, &result); err != nil {
		return TestRevision{}, err
	}
	return result, nil
}

// matchesTestEpisode 允许 SDK 重建时间窗，但要求原有采样率、帧数和完整机位集合不变。
func matchesTestEpisode(output, source Episode) bool {
	if output.Index != 0 || output.FPS != source.FPS || output.Length != source.Length || len(output.Cameras) != len(source.Cameras) {
		return false
	}
	for _, camera := range source.Cameras {
		if !slices.ContainsFunc(output.Cameras, func(candidate CameraSegment) bool { return candidate.Key == camera.Key }) {
			return false
		}
	}
	return true
}

// stageTestInput 只下载选中条目引用的原文件，SDK 通过固定行偏移和时间窗裁切共享分片。
func stageTestInput(ctx context.Context, root string, reader recordingObjectReader, input episodeInput) error {
	var total int64
	for _, object := range input.sample.objects() {
		name, ok := strings.CutPrefix(object.Key, input.location.Prefix)
		total += object.Size
		if !ok || !fs.ValidPath(name) || !releaseSourcePath.MatchString(name) || object.Size <= 0 || total > testByteLimit {
			return domain.Problem("DATASET_LIMIT", "dataset_id", "隔离测试源分片无效或超过大小限制")
		}
		body, err := reader.ReadSmall(ctx, input.account, input.location, object, maxVideoBytes)
		if err != nil {
			return err
		}
		path := filepath.Join(root, "source", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, body, 0600); err != nil {
			return err
		}
	}
	body, err := json.Marshal([]Sample{input.sample})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "members.json"), body, 0600)
}

// uploadTestFiles 仅转存协议内的文件，永不发布 SDK 本地缓存或临时数据。
func (s *OperatorTestData) uploadTestFiles(ctx context.Context, root, project string, location kodo.Location) ([]kodo.Object, error) {
	dir := filepath.Join(root, "dataset")
	var objects []kodo.Object
	var total int64
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if !releaseSourcePath.MatchString(name) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxVideoBytes || total > testByteLimit || len(objects) >= maxObjects {
			return invalidDataset("隔离结果文件无效或超出上限")
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		object, err := s.putTestFile(ctx, project, location, name, body)
		if err != nil {
			return err
		}
		objects = append(objects, object)
		return nil
	})
	return objects, err
}

// putTestFile 校验上传后回读的字节，保证 SDK 验证的内容与存储版本一致。
func (s *OperatorTestData) putTestFile(ctx context.Context, project string, location kodo.Location, name string, body []byte) (kodo.Object, error) {
	object, err := s.isolated.Put(ctx, project, location, location.Prefix+name, body)
	if err != nil {
		return kodo.Object{}, err
	}
	confirmed, err := s.isolated.ReadSmall(ctx, project, location, object, int64(len(body)))
	if err != nil {
		return kodo.Object{}, err
	}
	if !bytes.Equal(body, confirmed) {
		return kodo.Object{}, invalidDataset("隔离结果回读内容不一致")
	}
	return object, nil
}
