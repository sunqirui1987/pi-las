// 本文件读取 LeRobot 索引并生成 Episode 身份和修订，供预览与工作流复用。
package dataset

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const (
	// maxObjects 限制一次录制读取的对象数和分页数。
	maxObjects = 5000
	// readTimeout 限制索引读取及视频解码的时间。
	readTimeout = 30 * time.Second
)

// recordingSample 为 LeRobot 索引附上平台预览使用的身份与修订。
type recordingSample struct {
	ID       string
	Revision string
	// Record 保存解析出的 Episode 与对象引用。
	lerobot.Record
}

// readRecordingSamples 按当前授权读取完整索引，并生成有序的 Episode 样本。
func (s *DatasetService) readRecordingSamples(ctx context.Context, workspaceID string, location storage.Location) ([]recordingSample, error) {
	objects, err := s.listObjects(ctx, workspaceID, location)
	if err != nil {
		return nil, err
	}
	records, err := lerobot.Scan(ctx, s.storage, workspaceID, location, objects)
	if err != nil {
		return nil, err
	}
	samples := make([]recordingSample, 0, len(records))
	for _, record := range records {
		samples = append(samples, sampleFor(location, record))
	}
	return samples, nil
}

// listObjects 收齐页后按键排序；超过安全限制时失败，绝不保存不完整快照。
func (s *DatasetService) listObjects(ctx context.Context, workspaceID string, location storage.Location) ([]storage.Object, error) {
	if err := s.storage.AuthorizeRead(ctx, workspaceID, location); err != nil {
		return nil, err
	}
	var objects []storage.Object
	marker := ""
	seenMarkers := make(map[string]bool)
	seenKeys := make(map[string]bool)
	for {
		page, next, err := s.storage.List(ctx, workspaceID, location, marker)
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

// sampleFor 以目录和 Episode 编号生成标识；对象变化只影响修订摘要。
func sampleFor(location storage.Location, record lerobot.Record) recordingSample {
	identity := fmt.Sprintf("%q/%q/%q/%d", location.ConnectionID, location.Bucket, location.Prefix, record.Episode.Index)
	revision := identity
	for _, part := range record.Objects {
		revision += fmt.Sprintf("/%q/%q/%d/%d", part.Key, part.Hash, part.PutTime, part.Size)
	}
	return recordingSample{
		Record:   record,
		ID:       fmt.Sprintf("sample_%x", sha256.Sum256([]byte(identity))),
		Revision: fmt.Sprintf("%x", sha256.Sum256([]byte(revision))),
	}
}

// previewRevisionChanged 提示用户刷新目录，不返回旧位置或索引正文。
func previewRevisionChanged() error {
	return domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "录制索引或存储目录已变化，请刷新录制列表")
}
