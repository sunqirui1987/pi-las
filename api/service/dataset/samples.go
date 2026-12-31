// 本文件只传输发布清单内的录制，不写数据集登记、工作流和运行回执。
package dataset

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/directory"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const sampleManifestSHA256 = "ab00d0982636571e5150d4721645c6873db2e4c6caaad7ea0fea8f94b96ed827"

// SampleStorage 仅向已经授权的录制根新增公开样例。
type SampleStorage interface {
	// Lister 在已授权目录分页核验已有对象。
	directory.Lister
	// UploadSample 按授权根仅新增一个完整对象并核对回执。
	UploadSample(context.Context, string, storage.Location, storage.Object, []byte) error
}

// SampleMembers 每次写入前检查工作台成员是否仍然启用。
type SampleMembers interface {
	// ResolveWorkspace 按原操作人和工作台复核身份。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// SampleService 负责固定版本的本地校验、远端冲突检查和可重入上传。
type SampleService struct {
	members SampleMembers
	objects SampleStorage
}

// NewSampleService 共享网关的成员校验和录制授权，不缓存凭证。
func NewSampleService(members SampleMembers, objects SampleStorage) *SampleService {
	return &SampleService{members: members, objects: objects}
}

// sampleFile 只接受固定发布清单中的相对路径、字节数和内容指纹。
type sampleFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	ETag   string `json:"etag"`
	SHA256 string `json:"sha256"`
}

// readSample 限制读取长度，上传时重新读取并校验同一份字节，防止检查后文件被替换。
func readSample(dir *os.Root, name string, limit int64, expected string) ([]byte, error) {
	invalid := domain.Problem("INVALID_INPUT", "file", "本地样例缺失或已修改，请移走 test_data 目录并重新下载")
	info, err := dir.Lstat(name)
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

// sampleFiles 先固定清单再解释相对路径，不遍历目录或上传本机额外文件。
func sampleFiles(dir *os.Root) ([]sampleFile, error) {
	data, err := readSample(dir, "manifest.json", 1<<20, sampleManifestSHA256)
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Files []sampleFile `json:"files"`
	}
	if json.Unmarshal(data, &manifest) != nil || len(manifest.Files) != 72 {
		return nil, domain.Problem("INVALID_INPUT", "manifest", "测试数据清单无效")
	}
	return manifest.Files, nil
}

// pendingSamples 在首次写入之前核对所有同名文件，已经确认的对象不再提交。
func (s *SampleService) pendingSamples(ctx context.Context, workspace string, root storage.Location, files []sampleFile) ([]sampleFile, error) {
	folder := root
	folder.Prefix += storage.SamplePrefix
	objects, err := directory.List(ctx, s.objects, workspace, folder)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]storage.Object, len(objects))
	for _, object := range objects {
		existing[object.Key] = object
	}
	var pending []sampleFile
	for _, file := range files {
		key := folder.Prefix + file.Path
		if !storage.ValidKey(file.Path) || len(key) > 750 {
			return nil, domain.Problem("INVALID_INPUT", "location", "请检查录制目录长度和样例路径")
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

// Upload 只从固定的只读目录读取，部分成功时保留云端对象，下次按真实指纹补齐。
func (s *SampleService) Upload(ctx context.Context, root storage.Location, dir *os.Root) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if !root.Valid() || root.Artifact != "" {
		return storage.NoReadRoute()
	}
	files, err := sampleFiles(dir)
	if err != nil {
		return err
	}
	return s.uploadFiles(ctx, actor, root, dir, files)
}

// uploadFiles 在首次外发前预检全部文件，上传中不自动重试任何已发出的写入。
func (s *SampleService) uploadFiles(ctx context.Context, actor auth.Identity, root storage.Location, dir *os.Root, files []sampleFile) error {
	for _, file := range files {
		if _, err := readSample(dir, file.Path, file.Size, file.SHA256); err != nil {
			return err
		}
	}
	pending, err := s.pendingSamples(ctx, actor.WorkspaceID, root, files)
	if err != nil {
		return err
	}
	logger := logging.FromContext(ctx).With("connection_id", root.ConnectionID)
	logger.InfoContext(ctx, "test_data.validated", "pending", len(pending), "skipped", len(files)-len(pending))
	for i, file := range pending {
		data, err := readSample(dir, file.Path, file.Size, file.SHA256)
		if err != nil {
			return err
		}
		if _, err := s.members.ResolveWorkspace(ctx, actor.Subject, actor.WorkspaceID); err != nil {
			return err
		}
		object := storage.Object{
			Key:  root.Prefix + storage.SamplePrefix + file.Path,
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
