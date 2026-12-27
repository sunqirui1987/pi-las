// 本文件管理正式执行和普通算子测试共用的完整 LeRobot V3 数据通道。
package dataset

import (
	"context"
	"io/fs"
	"reflect"
	"sort"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// MaxBundleBytes 限制一次算子调用在服务内传输的完整数据集正文。
const MaxBundleBytes int64 = 32 << 20

// BundleFile 是数据集根目录下的一个安全相对路径及完整正文。
type BundleFile struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
}

// Bundle 是一个有界的完整 LeRobot V3 目录。
type Bundle struct {
	Files []BundleFile `json:"files"`
}

// TargetPin 固定本次执行选择的 TARGET 预留根。
type TargetPin struct {
	DatasetID string        `json:"dataset_id"`
	Format    Format        `json:"format"`
	Location  kodo.Location `json:"location"`
}

// RunOutput 是已写入并验证、尚未对普通读取发布的执行结果。
type RunOutput struct {
	Dataset  Dataset       `json:"dataset"`
	Snapshot Snapshot      `json:"snapshot"`
	Objects  []kodo.Object `json:"objects"`
	Target   TargetPin     `json:"target"`
	OutputID string        `json:"output_id"`
	Attempt  string        `json:"attempt"`
}

// RunDataRepository 保存完整快照，并在调用方事务中发布验证后的结果。
type RunDataRepository interface {
	// Dataset 读取指定共享范围内作为源或目标的登记，不读取存储正文。
	Dataset(context.Context, string, string) (Dataset, error)
	// Snapshot 按范围和标识读取不可变快照，供运行复核固定成员。
	Snapshot(context.Context, string, string) (Snapshot, error)
	// InsertSnapshot 持久化完整输入快照，参与调用方的运行受理事务。
	InsertSnapshot(context.Context, string, Snapshot) error
	// PinTarget 读取精确的 TARGET；发布时可要求持共享锁直至调用方事务提交。
	PinTarget(context.Context, string, string, bool) (TargetPin, error)
	// PublishRunOutput 在运行完成事务中登记已验证的结果和快照，不访问对象存储。
	PublishRunOutput(context.Context, string, Dataset, Snapshot) error
}

// RunStorage 只暴露精确源目录和服务端分配的运行尝试目录。
type RunStorage interface {
	// ListSource 读取授权源目录的完整对象清单，超过对象数或分页数上限时失败，不截断。
	ListSource(context.Context, string, kodo.Location, int) ([]kodo.Object, error)
	// ReadSource 按清单修订读取全部源对象；总字节数超限或任何修订不符时拒绝返回数据包。
	ReadSource(context.Context, string, kodo.Location, []kodo.Object, int64) ([]kodo.RunFile, error)
	// VerifySource 复核源授权和各对象修订，不读取正文。
	VerifySource(context.Context, string, kodo.Location, []kodo.Object) error
	// WriteAttempt 在固定目标下按产物及尝试标识分配目录，只新增对象；逐项回读成功后返回位置和修订。
	WriteAttempt(context.Context, string, kodo.Location, string, string, []kodo.RunFile) (kodo.Location, []kodo.Object, error)
	// ReadAttempt 在固定目标下回读原尝试，限定总字节数并复核对象修订。
	ReadAttempt(context.Context, string, kodo.Location, string, string, []kodo.Object, int64) ([]kodo.RunFile, error)
}

// RunData 装配运行数据仓储、Kodo 受限通道和 LeRobot 结构验证。
type RunData struct {
	repository RunDataRepository
	storage    RunStorage
}

// NewRunData 构造运行数据服务，不访问数据库或对象存储。
func NewRunData(repository RunDataRepository, storage RunStorage) *RunData {
	return &RunData{repository: repository, storage: storage}
}

// Freeze 读取并验证输入目录的全部对象，只准备快照而不持久化。
func (s *RunData) Freeze(ctx context.Context, datasetID string) (Snapshot, error) {
	identity, err := runIdentity(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	item, err := s.repository.Dataset(ctx, identity.WorkspaceID, datasetID)
	if err != nil {
		return Snapshot{}, err
	}
	if err := item.RequireReadable(); err != nil {
		return Snapshot{}, err
	}
	if item.PublishedSnapshotID != "" {
		snapshot, err := loadPublishedSnapshot(ctx, s.repository, identity.WorkspaceID, item)
		if err != nil {
			return Snapshot{}, err
		}
		if err := s.storage.VerifySource(ctx, identity.WorkspaceID, snapshot.Location, snapshot.Objects); err != nil {
			return Snapshot{}, err
		}
		return snapshot, nil
	}
	objects, err := s.storage.ListSource(ctx, identity.WorkspaceID, item.Location, maxObjects)
	if err != nil {
		return Snapshot{}, err
	}
	files, err := s.storage.ReadSource(ctx, identity.WorkspaceID, item.Location, objects, MaxBundleBytes)
	if err != nil {
		return Snapshot{}, err
	}
	members, err := validateRunBundle(ctx, files, item.Location, objects)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{ID: domain.ID("snap_"), DatasetID: item.ID, Location: item.Location, Members: members, Objects: objects}, nil
}

// SaveSnapshot 在调用方的受理和幂等回执事务中保存准备好的快照。
func (s *RunData) SaveSnapshot(ctx context.Context, snapshot Snapshot) error {
	identity, err := runIdentity(ctx)
	if err != nil {
		return err
	}
	if snapshot.ID == "" || snapshot.DatasetID == "" || !snapshot.Location.Valid() || snapshot.Members == nil || snapshot.Objects == nil {
		return domain.Problem("INVALID_INPUT", "snapshot", "输入快照不完整")
	}
	item, err := s.repository.Dataset(ctx, identity.WorkspaceID, snapshot.DatasetID)
	if err != nil {
		return err
	}
	if err := item.RequireReadable(); err != nil {
		return err
	}
	if item.PublishedSnapshotID != "" {
		if item.PublishedSnapshotID != snapshot.ID {
			return revisionConflict()
		}
		return nil
	}
	return s.repository.InsertSnapshot(ctx, identity.WorkspaceID, snapshot)
}

// ReadSnapshot 按固定对象修订读取源快照，并确认解析结果仍与快照一致。
func (s *RunData) ReadSnapshot(ctx context.Context, snapshotID string) (Snapshot, Bundle, error) {
	identity, err := runIdentity(ctx)
	if err != nil {
		return Snapshot{}, Bundle{}, err
	}
	snapshot, err := s.sourceSnapshot(ctx, identity.WorkspaceID, snapshotID)
	if err != nil {
		return Snapshot{}, Bundle{}, err
	}
	files, err := s.storage.ReadSource(ctx, identity.WorkspaceID, snapshot.Location, snapshot.Objects, MaxBundleBytes)
	if err != nil {
		return Snapshot{}, Bundle{}, err
	}
	members, err := validateRunBundle(ctx, files, snapshot.Location, snapshot.Objects)
	if err != nil {
		return Snapshot{}, Bundle{}, err
	}
	if !reflect.DeepEqual(members, snapshot.Members) {
		return Snapshot{}, Bundle{}, revisionConflict()
	}
	return snapshot, bundleFromRunFiles(files), nil
}

// ReadStaged 按固定 TARGET 回读阶段；验证通过才恢复检查点未序列化的快照位置。
func (s *RunData) ReadStaged(ctx context.Context, output RunOutput) (Snapshot, Bundle, error) {
	identity, err := runIdentity(ctx)
	if err != nil {
		return Snapshot{}, Bundle{}, err
	}
	location, err := s.validateOutput(ctx, identity.WorkspaceID, output, false)
	if err != nil {
		return Snapshot{}, Bundle{}, err
	}
	files, err := s.storage.ReadAttempt(ctx, identity.WorkspaceID, output.Target.Location, output.OutputID, output.Attempt, output.Objects, MaxBundleBytes)
	if err != nil {
		return Snapshot{}, Bundle{}, err
	}
	members, err := validateRunBundle(ctx, files, location, output.Objects)
	if err != nil {
		return Snapshot{}, Bundle{}, err
	}
	if !reflect.DeepEqual(members, output.Snapshot.Members) {
		return Snapshot{}, Bundle{}, revisionConflict()
	}
	snapshot := output.Snapshot
	snapshot.Location = location
	return snapshot, bundleFromRunFiles(files), nil
}

// RecheckSource 重新确认原始输入授权和全部对象修订，不下载对象正文。
func (s *RunData) RecheckSource(ctx context.Context, snapshotID string) error {
	identity, err := runIdentity(ctx)
	if err != nil {
		return err
	}
	snapshot, err := s.sourceSnapshot(ctx, identity.WorkspaceID, snapshotID)
	if err != nil {
		return err
	}
	return s.storage.VerifySource(ctx, identity.WorkspaceID, snapshot.Location, snapshot.Objects)
}

// Target 固定共享工作区内的结果根，返回值不允许调用方替换目录。
func (s *RunData) Target(ctx context.Context, targetDatasetID string) (TargetPin, error) {
	identity, err := runIdentity(ctx)
	if err != nil {
		return TargetPin{}, err
	}
	return s.repository.PinTarget(ctx, identity.WorkspaceID, targetDatasetID, false)
}

// ConfirmTarget 持锁核对测试结果目标，成功启用算子前不允许撤销写授权越过提交边界。
func (s *RunData) ConfirmTarget(ctx context.Context, target TargetPin) error {
	identity, err := runIdentity(ctx)
	if err != nil {
		return err
	}
	current, err := s.repository.PinTarget(ctx, identity.WorkspaceID, target.DatasetID, true)
	if err != nil {
		return err
	}
	if current != target {
		return kodo.NoReadRoute()
	}
	return nil
}

// Write 将完整结果写入独立尝试目录，回读并通过结构验证后才返回暂存结果。
func (s *RunData) Write(ctx context.Context, target TargetPin, outputID, attempt string, bundle Bundle) (RunOutput, error) {
	identity, err := runIdentity(ctx)
	if err != nil {
		return RunOutput{}, err
	}
	actual, err := s.repository.PinTarget(ctx, identity.WorkspaceID, target.DatasetID, false)
	if err != nil {
		return RunOutput{}, err
	}
	if actual != target || target.Format != LeRobotV3 {
		return RunOutput{}, kodo.NoReadRoute()
	}
	files, err := normalizeBundle(bundle)
	if err != nil {
		return RunOutput{}, err
	}
	location, objects, err := s.storage.WriteAttempt(ctx, identity.WorkspaceID, target.Location, outputID, attempt, files)
	if err != nil {
		return RunOutput{}, err
	}
	confirmed, err := s.storage.ReadAttempt(ctx, identity.WorkspaceID, target.Location, outputID, attempt, objects, MaxBundleBytes)
	if err != nil {
		return RunOutput{}, err
	}
	members, err := validateRunBundle(ctx, confirmed, location, objects)
	if err != nil {
		return RunOutput{}, err
	}
	datasetID := domain.ID("ds_")
	episodes := len(members)
	item := Dataset{ID: datasetID, Name: outputID, Format: LeRobotV3, Source: SourceKodo, Episodes: &episodes, Location: location}
	snapshot := Snapshot{ID: domain.ID("snap_"), DatasetID: datasetID, Location: location, Members: members, Objects: objects}
	return RunOutput{Dataset: item, Snapshot: snapshot, Objects: objects, Target: target, OutputID: outputID, Attempt: attempt}, nil
}

// Publish 在完成事务中锁定并复核 TARGET 后，仅发布已在事务外验证的结果元数据。
func (s *RunData) Publish(ctx context.Context, output RunOutput) error {
	identity, err := runIdentity(ctx)
	if err != nil {
		return err
	}
	location, err := s.validateOutput(ctx, identity.WorkspaceID, output, true)
	if err != nil {
		return err
	}
	if output.Snapshot.Location != location {
		return invalidRunOutput()
	}
	return s.repository.PublishRunOutput(ctx, identity.WorkspaceID, output.Dataset, output.Snapshot)
}

// sourceSnapshot 读取固定位置，登记换绑后仍从原目录读取。
func (s *RunData) sourceSnapshot(ctx context.Context, workspace, snapshotID string) (Snapshot, error) {
	snapshot, err := s.repository.Snapshot(ctx, workspace, snapshotID)
	if err != nil {
		return Snapshot{}, err
	}
	if !snapshot.Location.Valid() {
		return Snapshot{}, revisionConflict()
	}
	return snapshot, nil
}

// validateOutput 核对阶段绑定和清单；发布时持锁阻止授权撤销越过事务。
func (s *RunData) validateOutput(ctx context.Context, workspace string, output RunOutput, lock bool) (kodo.Location, error) {
	actual, err := s.repository.PinTarget(ctx, workspace, output.Target.DatasetID, lock)
	if err != nil {
		return kodo.Location{}, err
	}
	location, err := kodo.AttemptLocation(output.Target.Location, output.OutputID, output.Attempt)
	if err != nil {
		return kodo.Location{}, err
	}
	item, snapshot := output.Dataset, output.Snapshot
	if actual != output.Target || item.Format != LeRobotV3 || item.Format != actual.Format || item.Source != SourceKodo {
		return kodo.Location{}, invalidRunOutput()
	}
	if item.Location != location || (snapshot.Location != (kodo.Location{}) && snapshot.Location != location) {
		return kodo.Location{}, invalidRunOutput()
	}
	if item.ID == "" || snapshot.ID == "" || snapshot.DatasetID != item.ID || snapshot.Members == nil ||
		len(output.Objects) == 0 || !reflect.DeepEqual(output.Objects, snapshot.Objects) {
		return kodo.Location{}, invalidRunOutput()
	}
	return location, nil
}

// invalidRunOutput 隐藏私有位置，只报告阶段与固定计划不符。
func invalidRunOutput() error {
	return domain.Problem("CONFLICT", "output", "运行结果与固定目标或暂存清单不一致")
}

// runIdentity 限定运行数据只由共享工作区的有效操作身份访问。
func runIdentity(ctx context.Context) (auth.Identity, error) {
	identity, ok := auth.FromContext(ctx)
	if !ok {
		return auth.Identity{}, domain.Problem("UNAUTHENTICATED", "", "请提供有效的访问凭证")
	}
	if identity.WorkspaceID != domain.WorkspaceID || identity.Subject == "" || (identity.Kind != auth.ConsoleSession && identity.Kind != auth.ClientToken) {
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "运行数据只属于共享工作区")
	}
	return identity, nil
}

// normalizeBundle 拒绝越界、重复和超限文件，再按路径排序以稳定写回顺序。
func normalizeBundle(bundle Bundle) ([]kodo.RunFile, error) {
	files := make([]kodo.RunFile, 0, len(bundle.Files))
	seen := make(map[string]bool)
	var total int64
	for _, file := range bundle.Files {
		total += int64(len(file.Content))
		if !safeBundlePath(file.Path) || len(file.Content) == 0 || seen[file.Path] || total > MaxBundleBytes || len(files) >= maxObjects {
			return nil, domain.Problem("INVALID_INPUT", "bundle", "数据集文件路径、数量或总字节数无效")
		}
		seen[file.Path] = true
		files = append(files, kodo.RunFile{Path: file.Path, Content: file.Content})
	}
	if len(files) == 0 {
		return nil, invalidDataset("数据集目录不能为空")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// safeBundlePath 只允许数据集内的规范相对文件路径。
func safeBundlePath(path string) bool {
	return path != "" && len(path) <= 768 && fs.ValidPath(path) && !strings.HasSuffix(path, "/") && !strings.Contains(path, "\\")
}

// bundleFromRunFiles 将已验证的对象正文转成算子传输格式，不复制内容。
func bundleFromRunFiles(files []kodo.RunFile) Bundle {
	bundle := Bundle{Files: make([]BundleFile, 0, len(files))}
	for _, file := range files {
		bundle.Files = append(bundle.Files, BundleFile{Path: file.Path, Content: file.Content})
	}
	return bundle
}

// validateRunBundle 按同一 LeRobot 规则解析已通过授权和修订核验的完整数据包。
func validateRunBundle(ctx context.Context, files []kodo.RunFile, location kodo.Location, objects []kodo.Object) ([]Sample, error) {
	reader, err := newBundleReader(location, files, objects)
	if err != nil {
		return nil, err
	}
	return scanEpisodes(ctx, reader, domain.WorkspaceID, location, objects)
}

// revisionConflict 表示正文或 Episode 与固定的输入修订不一致。
func revisionConflict() error {
	return domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "运行数据解析结果与固定快照不一致")
}

// DatasetReference 标识可交给下游的完整 LeRobot V3 数据集及其固定修订。
type DatasetReference struct {
	DatasetID    string `json:"dataset_id"`
	SnapshotID   string `json:"snapshot_id"`
	Format       Format `json:"format"`
	EpisodeCount int    `json:"episode_count"`
}
