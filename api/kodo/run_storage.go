// 本文件为正式执行和普通算子测试提供受限的完整数据集读写通道。
package kodo

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// RunDirectory 隔离正式执行对象与结果区中的其他用途。
const RunDirectory = "_runs/"

var runOutputID = regexp.MustCompile("^out_[0-9a-f]{32}$")
var runAttemptID = regexp.MustCompile("^(attempt|lease)_[0-9a-f]{32}$")

// RunFile 是相对于一个数据集根的完整对象正文。
type RunFile struct {
	Path    string
	Content []byte
}

// RunGrants 分别解析源数据集、固定目标和已发布结果的精确授权。
type RunGrants interface {
	// RunSourceConnection 仅为当前获准的录制源或已发布结果的精确目录提供读取连接。
	RunSourceConnection(context.Context, string, Location) (Connection, error)
	// RunTargetConnection 只为与待写入 TARGET 精确匹配且仍获准的目录提供写入连接。
	RunTargetConnection(context.Context, string, Location) (Connection, error)
}

// RunStorage 不向普通数据集选择器暴露结果区父目录或未发布尝试目录。
type RunStorage struct {
	grants RunGrants
}

// NewRunStorage 注入每次操作都实时查询的运行授权。
func NewRunStorage(grants RunGrants) *RunStorage {
	return &RunStorage{grants: grants}
}

// ListSource 收齐精确数据集目录的对象修订，拒绝不完整分页和越界对象。
func (s *RunStorage) ListSource(ctx context.Context, workspace string, location Location, maxObjects int) ([]Object, error) {
	grant, err := s.grants.RunSourceConnection(ctx, workspace, location)
	if err != nil {
		return nil, err
	}
	client := clientForConnection(grant)
	var objects []Object
	marker := ""
	seenMarkers := make(map[string]bool)
	seenKeys := make(map[string]bool)
	for {
		page, next, err := client.List(ctx, workspace, location, marker)
		if err != nil {
			return nil, err
		}
		for _, object := range page {
			if seenKeys[object.Key] {
				return nil, revisionChanged()
			}
			seenKeys[object.Key] = true
			objects = append(objects, object)
		}
		if len(objects) > maxObjects || len(seenMarkers) >= maxObjects {
			return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "数据集对象数或分页数超过运行上限")
		}
		if next == "" {
			break
		}
		if seenMarkers[next] {
			return nil, storageReadError("下载数据包对象", 0)
		}
		seenMarkers[next] = true
		marker = next
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Key < objects[j].Key })
	return objects, nil
}

// ReadSource 按固定对象修订读取完整目录，每次读取均前后复核对象。
func (s *RunStorage) ReadSource(ctx context.Context, workspace string, location Location, objects []Object, maxBytes int64) ([]RunFile, error) {
	grant, err := s.grants.RunSourceConnection(ctx, workspace, location)
	if err != nil {
		return nil, err
	}
	return readRunFiles(ctx, clientForConnection(grant), workspace, location, objects, maxBytes)
}

// VerifySource 重新解析源授权并逐个核对固定对象修订，不下载对象正文。
func (s *RunStorage) VerifySource(ctx context.Context, workspace string, location Location, objects []Object) error {
	grant, err := s.grants.RunSourceConnection(ctx, workspace, location)
	if err != nil {
		return err
	}
	client := clientForConnection(grant)
	for _, object := range objects {
		if err := client.Verify(ctx, workspace, location, object); err != nil {
			return err
		}
	}
	return nil
}

// WriteAttempt 在固定目标下创建仅新增的独立尝试目录并回读每个对象。
func (s *RunStorage) WriteAttempt(ctx context.Context, workspace string, targetRoot Location, outputID, attempt string, files []RunFile) (Location, []Object, error) {
	grant, err := s.grants.RunTargetConnection(ctx, workspace, targetRoot)
	if err != nil {
		return Location{}, nil, err
	}
	location, err := AttemptLocation(targetRoot, outputID, attempt)
	if err != nil {
		return Location{}, nil, err
	}
	client := clientForConnection(grant)
	objects := make([]Object, 0, len(files))
	for _, file := range files {
		if !validRunPath(file.Path) || len(file.Content) == 0 {
			return Location{}, nil, domain.Problem("INVALID_INPUT", "bundle", "运行数据包含无效路径或空对象")
		}
		object, err := client.putObject(ctx, grant, location.Bucket, location.Prefix+file.Path, file.Content)
		if err != nil {
			return Location{}, nil, err
		}
		confirmed, err := client.ReadSmall(ctx, workspace, location, object, int64(len(file.Content)))
		if err != nil {
			return Location{}, nil, resultReadError(err)
		}
		if !bytes.Equal(confirmed, file.Content) {
			return Location{}, nil, revisionChanged()
		}
		objects = append(objects, object)
	}
	return location, objects, nil
}

// ReadAttempt 只允许服务端用固定目标和标识重建同一个尝试目录。
func (s *RunStorage) ReadAttempt(ctx context.Context, workspace string, targetRoot Location, outputID, attempt string, objects []Object, maxBytes int64) ([]RunFile, error) {
	grant, err := s.grants.RunTargetConnection(ctx, workspace, targetRoot)
	if err != nil {
		return nil, err
	}
	location, err := AttemptLocation(targetRoot, outputID, attempt)
	if err != nil {
		return nil, err
	}
	files, err := readRunFiles(ctx, clientForConnection(grant), workspace, location, objects, maxBytes)
	if err != nil {
		return nil, resultReadError(err)
	}
	return files, nil
}

// resultReadError 将读取故障定位到所选结果区，保留已有修订和授权错误。
func resultReadError(err error) error {
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != "STORAGE_UNAVAILABLE" {
		return err
	}
	result := *problem
	result.Message = "结果区回读失败。" + problem.Message
	return &result
}

// AttemptLocation 只根据固定 TARGET 和服务端标识生成隔离暂存目录。
func AttemptLocation(root Location, outputID, attempt string) (Location, error) {
	if !root.Valid() || !runOutputID.MatchString(outputID) || !runAttemptID.MatchString(attempt) {
		return Location{}, NoReadRoute()
	}
	location := root
	location.Prefix += RunDirectory + outputID + "/" + attempt + "/"
	if len(location.Prefix) > 900 || !location.Valid() {
		return Location{}, NoReadRoute()
	}
	return location, nil
}

func readRunFiles(ctx context.Context, client *Client, workspace string, location Location, objects []Object, maxBytes int64) ([]RunFile, error) {
	files := make([]RunFile, 0, len(objects))
	var total int64
	for _, object := range objects {
		path, ok := strings.CutPrefix(object.Key, location.Prefix)
		total += object.Size
		if !ok || !validRunPath(path) || object.Size <= 0 || total > maxBytes {
			return nil, domain.Problem("DATASET_LIMIT", "dataset_id", "运行数据路径或总字节数无效")
		}
		body, err := client.ReadSmall(ctx, workspace, location, object, object.Size)
		if err != nil {
			return nil, err
		}
		files = append(files, RunFile{Path: path, Content: body})
	}
	return files, nil
}

func validRunPath(path string) bool {
	return path != "" && len(path) <= 768 && fs.ValidPath(path) && !strings.HasSuffix(path, "/") && validKey(path)
}

type fixedGrants struct {
	connection Connection
}

func (g fixedGrants) ReadLocations(context.Context, string) ([]Location, error) {
	return nil, NoReadRoute()
}

func (g fixedGrants) ReadConnection(_ context.Context, workspaceID string, location Location) (Connection, error) {
	if workspaceID != g.connection.WorkspaceID || location.ConnectionID != g.connection.ConnectionID || location.Bucket != g.connection.Bucket || !strings.HasPrefix(location.Prefix, g.connection.Prefix) {
		return Connection{}, NoReadRoute()
	}
	return g.connection, nil
}

func clientForConnection(connection Connection) *Client {
	return NewClient(fixedGrants{connection: connection})
}
