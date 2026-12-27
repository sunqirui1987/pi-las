// 本文件列举 LeRobot v3 目录并生成有限的 Episode 索引预览。
package dataset

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// Format 是数据集登记的格式标识。
type Format string

const (
	previewSamples = 20
	maxObjects     = 5000
	maxSamples     = 20000
	readTimeout    = 30 * time.Second
)

// Sample 固定 Episode 的索引、读取范围和分片修订。
type Sample struct {
	ID       string        `json:"sample_id"`
	Revision string        `json:"input_revision"`
	Object   kodo.Object   `json:"object"`
	Episode  Episode       `json:"episode"`
	Source   episodeSource `json:"source"`
	Parts    []kodo.Object `json:"parts,omitempty"`
}

// PreviewSample 返回样本身份与 Episode 索引摘要。
type PreviewSample struct {
	ID       string  `json:"sample_id"`
	Revision string  `json:"input_revision"`
	Episode  Episode `json:"episode"`
}

// Issue 标记无法读取的目录索引，不包含客户数据正文。
type Issue struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// Preview 是完整索引的一个有界页面，不读取视频和轨迹正文。
type Preview struct {
	Samples  []PreviewSample `json:"samples"`
	Issues   []Issue         `json:"issues"`
	Empty    bool            `json:"empty"`
	Page     int             `json:"page"`
	Total    int             `json:"total"`
	PageSize int             `json:"page_size"`
}

// requireFormat 在访问存储前拒绝非 LeRobot v3 请求。
func requireFormat(format Format) error {
	if format != LeRobotV3 {
		return domain.Problem("UNSUPPORTED_FORMAT", "format", "仅支持 LeRobot v3（LEROBOT_V3）")
	}
	return nil
}

// recordingMembers 按当前授权读取完整索引，供目录预览与视频定位共用。
func (s *DatasetService) recordingMembers(ctx context.Context, workspaceID string, location kodo.Location) ([]Sample, error) {
	objects, err := s.listObjects(ctx, workspaceID, location)
	if err != nil {
		return nil, err
	}
	return scanEpisodes(ctx, s.storage, workspaceID, location, objects)
}

// previewMembers 按 Episode 顺序投影一页，末页收缩后仍返回有效页码。
func previewMembers(members []Sample, page int) Preview {
	total := len(members)
	lastPage := max(1, (total+previewSamples-1)/previewSamples)
	page = min(max(1, page), lastPage)
	start := (page - 1) * previewSamples
	result := Preview{
		Samples: []PreviewSample{}, Issues: []Issue{}, Empty: total == 0,
		Page: page, Total: total, PageSize: previewSamples,
	}
	for _, sample := range members[start:min(start+previewSamples, total)] {
		result.Samples = append(result.Samples, PreviewSample{
			ID: sample.ID, Revision: sample.Revision, Episode: sample.Episode,
		})
	}
	return result
}

// listObjects 收齐页后按键排序；超过安全限制时失败，绝不保存不完整快照。
func (s *DatasetService) listObjects(ctx context.Context, workspaceID string, location kodo.Location) ([]kodo.Object, error) {
	if err := s.storage.AuthorizeRead(ctx, workspaceID, location); err != nil {
		return nil, err
	}
	var objects []kodo.Object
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
	sort.Slice(objects, func(i, j int) bool { return objects[i].Key < objects[j].Key })
	return objects, nil
}

// IsRevisionChanged 供上层区分需要刷新输入的失败与可重试存储故障。
func IsRevisionChanged(err error) bool {
	var problem *domain.Error
	return errors.As(err, &problem) && problem.Code == "INPUT_REVISION_CHANGED"
}
