// 本文件按内容选择设备通道、容器摘要或 Episode 索引，媒体正文按需读取。
package dataset

import (
	"context"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/capture"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/rosbag2"
)

// previewSamples 是预览页最多返回的 Episode 数量。
const previewSamples = 20

// PreviewSample 返回样本身份与 Episode 索引摘要。
type PreviewSample struct {
	PrimaryAction string          `json:"primary_action,omitempty"`
	Origin        *Origin         `json:"origin,omitempty"`
	Annotations   []Annotation    `json:"annotations,omitempty"`
	ID            string          `json:"sample_id"`
	Revision      string          `json:"input_revision"`
	Episode       lerobot.Episode `json:"episode"`
}

// Preview 是完整索引的一个有界页面，不读取视频和轨迹正文。
type Preview struct {
	Recording  *capture.Playback       `json:"recording,omitempty"`
	Containers []formats.ContainerFile `json:"containers,omitempty"`
	Topics     []rosbag2.Topic         `json:"topics,omitempty"`
	Format     string                  `json:"format,omitempty"`
	Samples    []PreviewSample         `json:"samples"`
	Empty      bool                    `json:"empty"`
	Page       int                     `json:"page"`
	Total      int                     `json:"total"`
	PageSize   int                     `json:"page_size"`
}

// PreviewDataset 返回指定数据集的原生预览，读取授权在每个请求内重新检查。
func (s *DatasetService) PreviewDataset(ctx context.Context, id string, page int) (Preview, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return Preview{}, err
	}
	item, err := s.repository.Dataset(ctx, identity.WorkspaceID, id)
	if err != nil {
		return Preview{}, err
	}
	switch item.previewKind() {
	case "recording":
		index, err := s.recordings.Playback(ctx, id)
		if err != nil {
			return Preview{}, err
		}

		return Preview{Format: item.Format, Recording: &index, Samples: []PreviewSample{}, Page: 1, PageSize: previewSamples, Total: len(index.Streams)}, nil
	case "containers":
		check, err := s.CheckDirectory(ctx, item.Location)
		if err != nil {
			return Preview{}, err
		}
		if check.Format != item.Format {
			return Preview{}, previewRevisionChanged()
		}
		result, start, end := previewPage(len(check.Containers), page)
		result.Format = item.Format
		result.Samples = []PreviewSample{}
		result.Containers = check.Containers[start:end]
		result.Topics = check.Topics
		return result, nil
	}
	if err := item.requireEpisodes(); err != nil {
		return Preview{}, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	if item.Result != nil {
		if err := s.authorizeResult(read, identity.WorkspaceID, *item.Result); err != nil {
			return Preview{}, err
		}
		return resultPage(*item.Result, page), nil
	}
	samples, err := s.readRecordingSamples(read, identity.WorkspaceID, item.InputLocation())
	if err != nil {
		return Preview{}, err
	}
	result := recordingPage(samples, page)
	result.Format = item.Format
	return result, nil
}

// recordingPage 按 Episode 顺序投影录制索引；空录制返回空数组。
func recordingPage(samples []recordingSample, page int) Preview {
	result, start, end := previewPage(len(samples), page)
	result.Samples = make([]PreviewSample, 0, end-start)
	for _, sample := range samples[start:end] {
		result.Samples = append(result.Samples, sample.preview())
	}
	return result
}

// resultPage 返回固定索引与标注，不用当前录制覆盖已保存的结果。
func resultPage(snapshot ResultSnapshot, page int) Preview {
	result, start, end := previewPage(len(snapshot.Samples), page)
	result.Samples = snapshot.Samples[start:end]
	return result
}

// previewPage 将页码限制在有效范围内，并返回样本切片的半开区间。
func previewPage(total, page int) (Preview, int, int) {
	lastPage := max(1, (total+previewSamples-1)/previewSamples)
	page = min(max(1, page), lastPage)
	start := (page - 1) * previewSamples
	return Preview{Empty: total == 0, Page: page, Total: total, PageSize: previewSamples}, start, min(start+previewSamples, total)
}

// preview 投影可公开的 Episode 摘要，不返回底层对象清单。
func (sample recordingSample) preview() PreviewSample {
	return PreviewSample{Annotations: sample.Annotations, ID: sample.ID, Revision: sample.Revision, Episode: sample.Episode}
}

// ValidateAnnotations 对直接合并与算子发布执行相同的单条导出限制。
func (sample *PreviewSample) ValidateAnnotations() error {
	encoded, err := json.Marshal(sample.Annotations)
	if err != nil {
		return err
	}
	if len(sample.Annotations) > 64 || len(encoded) > 8<<20 {
		return domain.Problem("DATASET_LIMIT", "annotations", "标注数量或编码体积超出导出上限")
	}
	return nil
}
