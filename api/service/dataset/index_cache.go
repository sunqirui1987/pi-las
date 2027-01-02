// 本文件仅复用云端 LeRobot 索引正文，授权和对象清单每次都由 openRecording 重新读取。
package dataset

import (
	"context"
	"strings"
	"sync"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// indexKey 由本次授权范围和七牛列举的完整对象修订组成，替换同名对象后不可复用。
type indexKey struct {
	workspace string
	location  storage.Location
	object    storage.Object
}

// indexCache 限制索引正文总量和条目数量，不保存授权、链接、视频或轨迹。
type indexCache struct {
	mu      sync.Mutex
	entries map[indexKey][]byte
	size    int
}

// indexReader 仅传给 LeRobot 索引解析器，不参与后续的媒体、轨迹或导出读取。
type indexReader struct {
	files *recordingFiles
}

// ReadSmall 只按当前列表中的修订复用不可变正文；未命中时在锁外下载并校验。
func (r *indexReader) ReadSmall(ctx context.Context, workspace string, location storage.Location, object storage.Object, limit int64) ([]byte, error) {
	const maxBytes = 16 << 20
	const maxEntries = 256
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 持续语言存放在帧表，禁止把整份轨迹作为元数据留在跨请求缓存。
	if !strings.HasPrefix(object.Key, location.Prefix+"meta/") || object.Size <= 0 || object.Size > limit || object.Size > maxBytes || object.Hash == "" || object.PutTime <= 0 {
		return r.files.ReadSmall(ctx, workspace, location, object, limit)
	}
	key := indexKey{workspace: workspace, location: location, object: object}
	cache := &r.files.service.indexes
	cache.mu.Lock()
	cached := cache.entries[key]
	cache.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	body, err := r.files.ReadSmall(ctx, workspace, location, object, limit)
	if err != nil {
		return nil, err
	}
	if int64(len(body)) != object.Size {
		return nil, previewRevisionChanged()
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if existing := cache.entries[key]; existing != nil {
		return existing, nil
	}
	if cache.entries == nil || len(cache.entries) >= maxEntries || cache.size+len(body) > maxBytes {
		cache.entries = make(map[indexKey][]byte)
		cache.size = 0
	}
	cache.entries[key] = body
	cache.size += len(body)
	return body, nil
}
