// 本文件在登记、发布和交付时核对实际轨迹。索引引用的同一分片只顺序扫描一次。
package lerobot

import (
	"context"
	"math"
	"strings"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// assignShardOffsets 按已排序的全局 Episode 序号分配各文件内部的帧偏移。
func assignShardOffsets(records []Record) {
	lengths := make(map[string]int64)
	for i := range records {
		r := &records[i]
		r.shardStart = lengths[r.trajectory.Key]
		lengths[r.trajectory.Key] += r.Episode.Length
	}
	for i := range records {
		records[i].shardLength = lengths[records[i].trajectory.Key]
	}
}

// frameTimeMatches 容纳 float32 序列化舍入，但不允许偏移超过半帧。
func frameTimeMatches(stamp float64, frame int64, fps float64) bool {
	expected := float64(frame) / fps
	return finite(stamp) && math.Abs(stamp-expected) <= min(0.5/fps, max(1e-6, expected*1.2e-7))
}

// FrameIndex 将标准轨迹分片映射到有序 Episode，供整体校验和流式导出共用。
type FrameIndex map[storage.Object][]*Record

// NewFrameIndex 只遍历一次索引，避免逐个分片重复筛选全部 Episode。
func NewFrameIndex(records []Record) FrameIndex {
	index := make(FrameIndex)
	for i := range records {
		object := records[i].trajectory
		index[object] = append(index[object], &records[i])
	}
	return index
}

// ValidateFrames 核对所有轨迹正文，拒绝登记或发布有损坏分片的目录。
func ValidateFrames(ctx context.Context, reader ObjectReader, workspace string, location storage.Location, records []Record) error {
	if len(records) == 0 {
		return nil
	}
	for _, object := range records[0].Scores {
		body, err := reader.ReadSmall(ctx, workspace, location, object, MaxVideoBytes)
		if err != nil {
			return err
		}
		if err := ValidateScores(ctx, records, body); err != nil {
			return err
		}
	}
	index := NewFrameIndex(records)
	for _, record := range records {
		if record.shardStart != 0 {
			continue
		}
		body, err := reader.ReadSmall(ctx, workspace, location, record.trajectory, 128<<20)
		if err != nil {
			return err
		}
		if err := index.ValidateShard(ctx, record.trajectory, body); err != nil {
			return err
		}
	}
	return nil
}

// ValidateShard 逐帧核对分片内每条 Episode 的索引、时间和数值。导出时复用即将写入的字节。
func (shards FrameIndex) ValidateShard(ctx context.Context, object storage.Object, body []byte) error {
	rows := shards[object]
	invalid := invalidDataset("轨迹分片与 Episode 索引、数值或时间轴不符")
	if len(rows) == 0 {
		return invalid
	}
	keys := trajectoryKeys(rows[0].features)
	if _, err := trajectoryFields(rows[0].features, 0); err != nil {
		return err
	}
	var frame int64
	index := 0
	err := visitParquet(ctx, body, rows[0].shardLength, func(cols parquetColumns, row parquet.Row) error {
		if index >= len(rows) {
			return invalid
		}
		r := rows[index]
		task := cols.integer(row, "task_index")
		wrongEpisode := cols.integer(row, "episode_index") != r.Episode.Index
		wrongFrame := cols.integer(row, "frame_index") != frame || cols.integer(row, "index") != r.frameStart+frame
		wrongTime := !frameTimeMatches(cols.number(row, "timestamp"), frame, r.Episode.FPS)
		if wrongEpisode || wrongFrame || wrongTime || task < 0 || task >= r.taskCount {
			return invalid
		}
		for _, key := range keys {
			values := cols.values(row, key)
			if len(values) != vectorSize(r.features[key]) {
				return invalid
			}
			for _, v := range values {
				if v.IsNull() {
					return invalid
				}
				if strings.HasPrefix(key, "observation.cdr.") {
					if v.Kind() != parquet.ByteArray {
						return invalid
					}
					continue
				}
				if v.Kind() != parquet.Float && v.Kind() != parquet.Double || !finite(asNumber(v)) || math.Abs(asNumber(v)) > math.MaxFloat32 {
					return invalid
				}
			}
		}
		frame++
		if frame == r.Episode.Length {
			index++
			frame = 0
		}
		return nil
	})
	if err != nil {
		return err
	}
	if index != len(rows) {
		return invalid
	}
	return nil
}

// ValidateScores 核对稀疏评分的两套帧编号，允许缺帧与乱序，拒绝重复或串到其他示范。
func ValidateScores(ctx context.Context, records []Record, body []byte) error {
	if len(records) == 0 {
		return invalidDataset("评分缺少示范索引")
	}
	last := records[len(records)-1]
	seen := make(map[int64]bool)
	return visitParquet(ctx, body, last.frameStart+last.Episode.Length, func(cols parquetColumns, row parquet.Row) error {
		episode := cols.integer(row, "episode_index")
		frame := cols.integer(row, "frame_index")
		index := cols.integer(row, "index")
		if episode < 0 || episode >= int64(len(records)) || frame < 0 || frame >= records[episode].Episode.Length ||
			index != records[episode].frameStart+frame || seen[index] {
			return invalidDataset("逐帧评分重复或与示范索引不一致")
		}
		seen[index] = true
		return nil
	})
}
