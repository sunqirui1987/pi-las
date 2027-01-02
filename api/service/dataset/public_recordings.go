// 本文件只传输发布清单内的录制，不写数据集登记、工作流和运行回执。
package dataset

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/directory"
	"github.com/sunqirui1987/pi-las/api/storage"
)

//go:embed recordings_manifest.json
var recordingManifest []byte

const recordingManifestSHA256 = "ab00d0982636571e5150d4721645c6873db2e4c6caaad7ea0fea8f94b96ed827"

// PublicRecordingStorage 仅向已经授权的录制根新增公开实录。
type PublicRecordingStorage interface {
	// Lister 在已授权目录分页核验已有对象。
	directory.Lister
	// ReadSmall 只读取已核准的实录对象并核对云端修订。
	ReadSmall(context.Context, string, storage.Location, storage.Object, int64) ([]byte, error)
	// UploadSample 按授权根仅新增一个完整对象并核对回执。
	UploadSample(context.Context, string, storage.Location, storage.Object, []byte) error
}

// RecordingMembers 每次写入前检查工作台成员是否仍然启用。
type RecordingMembers interface {
	// ResolveWorkspace 按原操作人和工作台复核身份。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// PublicRecordingService 负责固定版本的清单校验、远端冲突检查和可重入上传。
type PublicRecordingService struct {
	members RecordingMembers
	objects PublicRecordingStorage
}

// NewPublicRecordingService 共享网关的成员校验和录制授权，不缓存凭证。
func NewPublicRecordingService(members RecordingMembers, objects PublicRecordingStorage) *PublicRecordingService {
	return &PublicRecordingService{members: members, objects: objects}
}

// releaseFile 只接受固定发布清单中的相对路径、字节数和内容指纹。
type releaseFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	ETag   string `json:"etag"`
	SHA256 string `json:"sha256"`
}

// readRecordingFile 限制读取长度，上传时重新读取并校验同一份字节，防止检查后文件被替换。
func readRecordingFile(dir fs.FS, name string, limit int64, expected string) ([]byte, error) {
	invalid := domain.Problem("INVALID_INPUT", "file", "发布包中的实录文件缺失或摘要不符")
	info, err := fs.Lstat(dir, name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, invalid
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	body := make([]byte, info.Size()+1)
	n, err := io.ReadFull(f, body)
	if err != io.ErrUnexpectedEOF || int64(n) != info.Size() {
		return nil, invalid
	}
	body = body[:n]
	digest := sha256.Sum256(body)
	if hex.EncodeToString(digest[:]) != expected {
		return nil, invalid
	}
	return body, nil
}

// releaseFiles 从随版本交付的只读清单确定所有云端对象，禁止从本机数据目录推断。
func releaseFiles() ([]releaseFile, error) {
	data := recordingManifest
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != recordingManifestSHA256 {
		return nil, domain.Problem("INVALID_INPUT", "manifest", "内置发布清单不匹配")
	}
	var manifest struct {
		Files []releaseFile `json:"files"`
	}
	if json.Unmarshal(data, &manifest) != nil || len(manifest.Files) != 72 {
		return nil, domain.Problem("INVALID_INPUT", "manifest", "实录清单无效")
	}
	return manifest.Files, nil
}

// pendingRecordings 在首次写入之前核对所有同名文件，已经确认的对象不再提交。
func (s *PublicRecordingService) pendingRecordings(ctx context.Context, workspace string, root storage.Location, files []releaseFile) ([]releaseFile, error) {
	folder := storage.SampleFolder(root)
	objects, err := directory.List(ctx, s.objects, workspace, folder)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]storage.Object, len(objects))
	for _, object := range objects {
		existing[object.Key] = object
	}
	var pending []releaseFile
	for _, file := range files {
		key := folder.Prefix + file.Path
		if !storage.ValidKey(file.Path) || len(key) > 750 {
			return nil, domain.Problem("INVALID_INPUT", "location", "请检查录制目录长度和实录路径")
		}
		remote, ok := existing[key]
		if !ok {
			pending = append(pending, file)
			continue
		}
		if remote.Size != file.Size || remote.Hash != file.ETag {
			return nil, domain.Problem("CONFLICT", "location", "录制来源的 test_data 目录内存在内容不同的同名文件，未覆盖")
		}
	}
	return pending, nil
}

// Missing 先核对七牛全部同名对象，已经齐备时不请求 GitHub。
func (s *PublicRecordingService) Missing(ctx context.Context, root storage.Location) (int, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return 0, err
	}
	if !root.Valid() || root.Artifact != "" {
		return 0, storage.NoReadRoute()
	}
	files, err := releaseFiles()
	if err != nil {
		return 0, err
	}
	pending, err := s.pendingRecordings(ctx, actor.WorkspaceID, root, files)
	return len(pending), err
}

// Upload 仅接受已固定摘要的发布包，直接按清单读取，不解压到工作台。
func (s *PublicRecordingService) Upload(ctx context.Context, root storage.Location, dir fs.FS) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if !root.Valid() || root.Artifact != "" {
		return storage.NoReadRoute()
	}
	files, err := releaseFiles()
	if err != nil {
		return err
	}
	return s.uploadFiles(ctx, actor, root, dir, files)
}

// uploadFiles 在首次外发前预检全部文件，上传中不自动重试任何已发出的写入。
func (s *PublicRecordingService) uploadFiles(ctx context.Context, actor auth.Identity, root storage.Location, dir fs.FS, files []releaseFile) error {
	for _, file := range files {
		if _, err := readRecordingFile(dir, file.Path, file.Size, file.SHA256); err != nil {
			return err
		}
	}
	pending, err := s.pendingRecordings(ctx, actor.WorkspaceID, root, files)
	if err != nil {
		return err
	}
	logger := logging.FromContext(ctx).With("connection_id", root.ConnectionID)
	logger.InfoContext(ctx, "test_data.validated", "pending", len(pending), "skipped", len(files)-len(pending))
	for i, file := range pending {
		data, err := readRecordingFile(dir, file.Path, file.Size, file.SHA256)
		if err != nil {
			return err
		}
		if _, err := s.members.ResolveWorkspace(ctx, actor.Subject, actor.WorkspaceID); err != nil {
			return err
		}
		object := storage.Object{
			Key:  storage.SampleFolder(root).Prefix + file.Path,
			Hash: file.ETag,
			Size: file.Size,
		}
		if err := s.objects.UploadSample(ctx, actor.WorkspaceID, root, object, data); err != nil {
			return err
		}
		logger.InfoContext(ctx, "test_data.uploaded", "completed", i+1, "total", len(pending))
	}
	return nil
}

// ReplayFiles 从七牛按修订读取指定双机位短片及完整录制的轨迹和任务表，不复制完整视频。
func (s *PublicRecordingService) ReplayFiles(ctx context.Context, root storage.Location, clips []string) (map[string][]byte, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	files, err := releaseFiles()
	if err != nil {
		return nil, err
	}
	folder := storage.SampleFolder(root)
	objects, err := directory.List(ctx, s.objects, actor.WorkspaceID, folder)
	if err != nil {
		return nil, err
	}
	pinned := make(map[string]storage.Object)
	for _, obj := range objects {
		pinned[obj.Key] = obj
	}
	result := make(map[string][]byte)
	for _, file := range files {
		selected := strings.HasPrefix(file.Path, "episodes/") && (strings.Contains(file.Path, "/data/") || strings.HasSuffix(file.Path, "/meta/tasks.parquet"))
		for _, clip := range clips {
			if strings.HasPrefix(file.Path, clip) {
				selected = true
			}
		}
		if !selected {
			continue
		}
		obj, ok := pinned[folder.Prefix+file.Path]
		if !ok || obj.Hash != file.ETag || obj.Size != file.Size {
			return nil, domain.Problem("INPUT_REVISION_CHANGED", "storage", "七牛回放来源已变化")
		}
		if _, err := s.members.ResolveWorkspace(ctx, actor.Subject, actor.WorkspaceID); err != nil {
			return nil, err
		}
		body, err := s.objects.ReadSmall(ctx, actor.WorkspaceID, folder, obj, file.Size)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(body)
		if hex.EncodeToString(digest[:]) != file.SHA256 {
			return nil, domain.Problem("INVALID_SAMPLE", "storage", "七牛回放内容与实录摘要不符")
		}
		result[file.Path] = body
	}
	return result, nil
}
