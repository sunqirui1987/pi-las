// Package directory 只在授权目录列举并校验对象修订，具体内容由格式读取器解释。
package directory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const maxObjects = 5000

// Lister 按工作台复核授权并分页读取目录，不读取文件正文。
type Lister interface {
	// AuthorizeRead 复核当前目录授权。
	AuthorizeRead(context.Context, string, storage.Location) error
	// List 分页读取对象索引。
	List(context.Context, string, storage.Location, string) ([]storage.Object, string, error)
}

// Reader 以固定工作台和位置读取目录，不接受任意下载地址。
type Reader interface {
	// Lister 复核录制根并列举所有对象。
	Lister
	// Reader 按对象修订读取有限正文或文件头。
	formats.Reader
	// Verify 确认预检期间内容未变化。
	Verify(context.Context, string, storage.Location, storage.Object) error
}

// List 收齐页后按键排序；超过安全限制时失败，绝不保存不完整快照。
func List(ctx context.Context, reader Lister, workspaceID string, location storage.Location) ([]storage.Object, error) {
	if err := reader.AuthorizeRead(ctx, workspaceID, location); err != nil {
		return nil, err
	}
	var objects []storage.Object
	marker := ""
	seenMarkers := make(map[string]bool)
	seenKeys := make(map[string]bool)
	for {
		page, next, err := reader.List(ctx, workspaceID, location, marker)
		if err != nil {
			return nil, err
		}
		for _, object := range page {
			if seenKeys[object.Key] {
				return nil, domain.Problem("INPUT_REVISION_CHANGED", "location", "目录列举期间返回了重复对象，请重新读取")
			}
			seenKeys[object.Key] = true
			objects = append(objects, object)
		}
		if len(objects) > maxObjects || len(seenMarkers) >= maxObjects {
			return nil, domain.Problem("DATASET_LIMIT", "location", "目录对象数或分页数超过读取上限")
		}
		if next == "" {
			break
		}
		if seenMarkers[next] {
			return nil, domain.Problem("STORAGE_UNAVAILABLE", "location", "存储返回了重复的分页位置")
		}
		seenMarkers[next] = true
		marker = next
	}
	sort.Slice(objects, func(i, j int) bool {
		return objects[i].Key < objects[j].Key
	})
	return objects, nil
}

// Check 校验录制结构与对象修订，防止预检后登记不同的录制。
func Check(ctx context.Context, reader Reader, workspaceID string, location storage.Location, objects []storage.Object) (formats.Report, error) {
	for _, object := range objects {
		path, ok := strings.CutPrefix(object.Key, location.Prefix)
		if !ok || !validRecordingPath(path) {
			return formats.Report{}, domain.Problem("INVALID_INPUT", "location", "录制目录包含无效的对象路径")
		}
		if strings.HasSuffix(path, "/meta/info.json") {
			return formats.Report{}, domain.Problem("INVALID_INPUT", "location", "所选目录包含嵌套录制，请选择单份录制的根目录")
		}
	}
	check, err := formats.Inspect(ctx, reader, workspaceID, location, objects)
	if err != nil {
		return formats.Report{}, err
	}
	check.Revision, err = VerifyRevision(ctx, reader, workspaceID, location, objects)
	return check, err
}

// VerifyRevision 复核本次解析使用的有序对象清单，避免另一次列举与实际输入不一致。
func VerifyRevision(ctx context.Context, reader Reader, workspaceID string, location storage.Location, objects []storage.Object) (string, error) {
	digest := sha256.New()
	encoder := json.NewEncoder(digest)
	if err := encoder.Encode(location); err != nil {
		return "", err
	}
	// 列举结果已按键排序；每个对象都复查修订，包括非 Episode 对象。
	for _, object := range objects {
		if err := reader.Verify(ctx, workspaceID, location, object); err != nil {
			return "", err
		}
		if err := encoder.Encode(object); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

// validRecordingPath 拒绝无效的录制相对路径。
func validRecordingPath(path string) bool {
	return path != "." && len(path) <= 768 && fs.ValidPath(path) && !strings.ContainsRune(path, '\\')
}
