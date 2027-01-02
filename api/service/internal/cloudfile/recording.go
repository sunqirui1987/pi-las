// 本文件在采集封存和后台转换时统一登记逻辑文件和共享视频，保持官方文件路径独立。
package cloudfile

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// recordingEntry 只记录同一托管根内的相对键、字节数与内容校验值。
type recordingEntry struct {
	Key    string `json:"key"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// WriteRecording 先验证全部目标，再写文件，最后写逻辑路径表。任一失败均不发布录制。
func WriteRecording(ctx context.Context, store Store, workspace string, root, source storage.Location, prefix string, files map[string][]byte) (map[string]entity.CloudFile, error) {
	paths := slices.Sorted(maps.Keys(files))
	keys := make(map[string]string, len(paths))
	for _, path := range paths {
		key := storage.RecordingKey(workspace, prefix, path, files[path])
		if !storage.ValidKey(path) || path == "objects.json" || !storage.ValidKey(key) {
			return nil, domain.Problem("INVALID_INPUT", "file", "录制文件路径无效")
		}
		if source.Bucket == root.Bucket && strings.HasPrefix(root.Prefix+key, source.Prefix) {
			return nil, domain.Problem("INVALID_INPUT", "location", "托管文件不能写入待转换的录制目录")
		}
		keys[path] = key
	}
	refs := make(map[string]entity.CloudFile, len(paths))
	entries := make(map[string]recordingEntry, len(paths))
	for _, path := range paths {
		ref, err := Write(ctx, store, workspace, root, keys[path], files[path])
		if err != nil {
			return nil, err
		}
		refs[path] = ref
		entries[path] = recordingEntry{Key: ref.ObjectKey, Bytes: ref.Size, SHA256: ref.Digest}
	}
	body, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}
	if _, err := Write(ctx, store, workspace, root, prefix+"objects.json", body); err != nil {
		return nil, err
	}
	return refs, nil
}
