// 本文件按本次授权解析训练机所需的帧范围和不透明分片编号，不接受对象路径或远端 URL。
package dataset

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"path"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TrainingEpisode 保留原始局部编号和分片全局帧偏移，输出顺序由外层数组确定。
type TrainingEpisode struct {
	ReviewRequired bool              `json:"review_required"`
	TimelineSource string            `json:"timeline_source,omitempty"`
	Supplements    []TrainingLabel   `json:"supplements,omitempty"`
	Source         string            `json:"source"`
	Offset         int64             `json:"offset"`
	Info           string            `json:"info"`
	Tasks          string            `json:"tasks"`
	Data           string            `json:"data"`
	Scores         map[string]string `json:"scores,omitempty"`
	Videos         map[string]string `json:"videos"`
	Sample         PreviewSample     `json:"sample"`
}

// TrainingLabel 独立保存其他结果的标注与动作段，不覆盖原始轨迹或拼接冲突时间线。
type TrainingLabel struct {
	Alias  string        `json:"alias"`
	Sample PreviewSample `json:"sample"`
}

// trainingRef 由已核验的录制索引产生，严禁返回客户端。
type trainingRef struct {
	files  *recordingFiles
	object storage.Object
}

// TrainingIndex 只序列化逻辑示范及分片编号，授权根和对象修订留在服务端。
type TrainingIndex struct {
	Episodes []TrainingEpisode `json:"episodes"`
	location storage.Location
	sources  map[string]storage.Location
	rows     map[string]TrainingEpisode
	refs     map[string]trainingRef
}

// add 保留共用分片的同一编号，每个视频有独立起点。只缓存读引用，不保存视频正文。
func (idx *TrainingIndex) add(key string, record recordingSample, sample PreviewSample) {
	ref := func(object storage.Object) string {
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q/%q/%q/%d/%d", key, object.Key, object.Hash, object.Size, object.PutTime))))
		idx.refs[id] = trainingRef{files: record.files, object: object}
		return id
	}
	info, tasks, data, start := record.TrainingFiles()
	row := TrainingEpisode{
		Source: key,
		Offset: start,
		Info:   ref(info),
		Tasks:  ref(tasks),
		Data:   ref(data),
		Videos: make(map[string]string),
		Sample: sample,
	}
	for _, camera := range record.Episode.Cameras {
		row.Videos[camera.Key] = ref(camera.Object)
	}
	if len(record.Scores) > 0 {
		row.Scores = make(map[string]string)
		for _, object := range record.Scores {
			name := strings.TrimSuffix(path.Base(object.Key), ".parquet")
			row.Scores[name] = ref(object)
		}
	}
	idx.rows[record.ID] = row
}

// TrainingIndex 以已复核的发布人身份核对每个来源的修订，不预取视频。
func (s *DatasetService) TrainingIndex(ctx context.Context, id, revision, labels string) (*TrainingIndex, error) {
	idx := &TrainingIndex{
		rows: make(map[string]TrainingEpisode),
		refs: make(map[string]trainingRef),
	}
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	input, err := s.trainingIndex(ctx, actor, id, idx, labels)
	if err != nil {
		return nil, err
	}
	if input.Revision != revision || input.Labels != labels {
		return nil, previewRevisionChanged()
	}
	idx.rows = nil
	return idx, nil
}

// TrainingShard 缓存命中仍以当前发布人复查登记位置和目录权限。存储适配器按对象修订限制实际读取。
func (s *DatasetService) TrainingShard(ctx context.Context, id string, idx *TrainingIndex, part string) ([]byte, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	ref, ok := idx.refs[part]
	if !ok || ref.files.workspace != actor.WorkspaceID {
		return nil, domain.Problem("NOT_FOUND", "part", "训练分片不存在")
	}
	item, err := s.repository.Dataset(ctx, actor.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	if item.Result != nil {
		if err := s.writer.CheckResultRoot(ctx, actor.WorkspaceID, resultRoot(item.Manifest)); err != nil {
			return nil, err
		}
		if item.Result.Location != idx.location || !maps.Equal(item.Result.Sources, idx.sources) {
			return nil, previewRevisionChanged()
		}
	} else if item.InputLocation() != idx.location {
		return nil, previewRevisionChanged()
	}
	files := ref.files
	if _, managed := files.location.CaptureDataset(); !managed {
		if err := s.storage.AuthorizeRead(ctx, actor.WorkspaceID, files.location.Original()); err != nil {
			return nil, err
		}
	}
	return files.ReadSmall(ctx, actor.WorkspaceID, files.location, ref.object, maxVideoBytes)
}
