// 本文件只读共享数据集引用的封存录制。时间索引与分片正文分别读取。
package capture

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// Playback 描述录制相对时钟和通道，不暴露上传凭证或内部授权编号。
type Playback struct {
	Duration string           `json:"duration_ns"`
	Streams  []PlaybackStream `json:"streams"`
}

// PlaybackStream 保留声明顺序和通道内递增片号，频率仅为标称值。
type PlaybackStream struct {
	// Stream 复用封存时校验的通道声明。
	Stream
	Samples int            `json:"samples"`
	Parts   []PlaybackPart `json:"parts"`
}

// PlaybackPart 使用十进制纳秒保留原始分片起点。
type PlaybackPart struct {
	Seq   int    `json:"seq"`
	Start string `json:"start_ns"`
}

// sharedCapture 每次读取都复核共享引用，不能使用私有采集编号访问。
func (s *Service) sharedCapture(ctx context.Context, datasetID string) (entity.Capture, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return entity.Capture{}, err
	}
	return s.repo.SharedRecording(ctx, actor.WorkspaceID, datasetID)
}

// Playback 从有序分片索引取得每路实际样本数，不查询正文。
func (s *Service) Playback(ctx context.Context, datasetID string) (Playback, error) {
	row, err := s.sharedCapture(ctx, datasetID)
	if err != nil {
		return Playback{}, err
	}
	var declaration Begin
	if err := json.Unmarshal(row.Declaration, &declaration); err != nil {
		return Playback{}, err
	}
	parts, err := s.repo.Parts(ctx, row)
	if err != nil {
		return Playback{}, err
	}
	if row.DurationNS == nil || len(parts) != row.Parts {
		return Playback{}, domain.Problem("CONFLICT", "", "录制索引不完整")
	}
	index := Playback{Duration: strconv.FormatInt(*row.DurationNS, 10)}
	for _, stream := range declaration.Streams {
		channel := PlaybackStream{Stream: stream}
		for _, part := range parts {
			if part.Channel != stream.Key {
				continue
			}
			if part.Seq != len(channel.Parts) {
				return Playback{}, domain.Problem("CONFLICT", "", "录制分片不连续")
			}
			channel.Samples += part.Samples
			channel.Parts = append(channel.Parts, PlaybackPart{
				Seq:   part.Seq,
				Start: strconv.FormatInt(part.StartNS, 10),
			})
		}
		if len(channel.Parts) == 0 {
			return Playback{}, domain.Problem("CONFLICT", "", "录制通道缺少分片")
		}
		index.Streams = append(index.Streams, channel)
	}
	return index, nil
}

// PlaybackSamples 只返回该数据集已核验的一个分片，沿用设备协议的 JSONL 正文。
func (s *Service) PlaybackSamples(ctx context.Context, datasetID, channel string, seq int) (string, error) {
	row, err := s.sharedCapture(ctx, datasetID)
	if err != nil {
		return "", err
	}
	if !identifier.MatchString(channel) || seq < 0 || seq >= maxParts {
		return "", invalid("channel", "请检查通道和片号")
	}
	data, err := s.repo.Payload(ctx, entity.CapturePart{
		WorkspaceID: row.WorkspaceID,
		RecordingID: row.ID,
		Channel:     channel,
		Seq:         seq,
	})
	if err != nil {
		return "", err
	}
	var part Part
	if err := json.Unmarshal(data, &part); err != nil {
		return "", err
	}
	return part.JSONL, nil
}
