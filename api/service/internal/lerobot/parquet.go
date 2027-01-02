// 本文件写入 LeRobot 的任务、单 Episode 索引与逐帧列，向量采用 Arrow LIST。
package lerobot

import (
	"bytes"
	"context"
	"math"

	"github.com/parquet-go/parquet-go"
)

// taskRow 的文本列作为 pandas 索引供 SDK 通过任务名查找 task_index。
type taskRow struct {
	Index int64  `parquet:"task_index"`
	Task  string `parquet:"__index_level_0__"`
}

const pandasIndex = `{"index_columns":["__index_level_0__"],"column_indexes":[],"columns":[{"name":"task_index","field_name":"task_index","pandas_type":"int64","numpy_type":"int64","metadata":null},{"name":null,"field_name":"__index_level_0__","pandas_type":"unicode","numpy_type":"object","metadata":null}],"pandas_version":"2.2.3"}`

// tables 先固定任务与数据索引，所有相机与轨迹都从第零帧开始。
func (e *episode) tables(ctx context.Context, task string, files map[string][]byte) error {
	var tasks bytes.Buffer
	if err := parquet.Write(&tasks, []taskRow{{Task: task}}, parquet.KeyValueMetadata("pandas", pandasIndex)); err != nil {
		return err
	}
	files["meta/tasks.parquet"] = tasks.Bytes()
	group := parquet.Group{"tasks": parquet.List(parquet.String())}
	values := map[string]parquet.Value{"tasks": parquet.ByteArrayValue([]byte(task))}
	for _, key := range []string{"episode_index", "length", "dataset_from_index", "dataset_to_index", "data/chunk_index", "data/file_index", "meta/episodes/chunk_index", "meta/episodes/file_index"} {
		group[key] = parquet.Int(64)
		values[key] = parquet.Int64Value(0)
	}
	values["length"] = parquet.Int64Value(int64(e.frames))
	values["dataset_to_index"] = values["length"]
	for name, f := range e.features {
		if f.Video == nil {
			continue
		}
		prefix := "videos/" + name + "/"
		for _, key := range []string{"chunk_index", "file_index"} {
			group[prefix+key] = parquet.Int(64)
			values[prefix+key] = parquet.Int64Value(0)
		}
		for _, key := range []string{"from_timestamp", "to_timestamp"} {
			group[prefix+key] = parquet.Leaf(parquet.DoubleType)
			values[prefix+key] = parquet.DoubleValue(0)
		}
		values[prefix+"to_timestamp"] = parquet.DoubleValue(float64(e.frames) / float64(e.fps))
	}
	schema := parquet.NewSchema("episode", group)
	var row parquet.Row
	for i, path := range schema.Columns() {
		level := 0
		if path[0] == "tasks" {
			level = 1
		}
		row = append(row, values[path[0]].Level(0, level, i))
	}
	var index bytes.Buffer
	writer := parquet.NewWriter(&index, schema)
	if _, err := writer.WriteRows([]parquet.Row{row}); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	files["meta/episodes/chunk-000/file-000.parquet"] = index.Bytes()
	data, err := e.trajectory(ctx)
	if err != nil {
		return err
	}
	files["data/chunk-000/file-000.parquet"] = data
	return nil
}

// trajectory 每次只构造一行，按 schema 叶列顺序写入，限制重采样后的膨胀。
func (e *episode) trajectory(ctx context.Context) ([]byte, error) {
	group := make(parquet.Group)
	for key, f := range e.features {
		switch f.Dtype {
		case "int64":
			group[key] = parquet.Int(64)
		case "string":
			group[key] = parquet.String()
		case "float32":
			group[key] = parquet.Leaf(parquet.FloatType)
			// SDK 对 shape=[1] 使用标量，只有多维向量才声明 LIST。
			if f.Shape[0] > 1 {
				group[key] = parquet.List(group[key])
			}
		}
	}
	schema := parquet.NewSchema("frame", group)
	columns := schema.Columns()
	var buf bytes.Buffer
	w := parquet.NewWriter(&buf, schema)
	var row parquet.Row
	times := make(map[string]*Channel)
	for _, c := range e.channels {
		times["pi_las.time_ns."+c.Key] = c
	}
	var encodedBytes int
	for i := range e.frames {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row = row[:0]
		for col, path := range columns {
			switch key := path[0]; key {
			case "index", "frame_index":
				row = append(row, parquet.Int64Value(int64(i)).Level(0, 0, col))
			case "episode_index", "task_index":
				row = append(row, parquet.Int64Value(0).Level(0, 0, col))
			case "timestamp":
				row = append(row, parquet.FloatValue(float32(i)/float32(e.fps)).Level(0, 0, col))
			default:
				if channel := times[key]; channel != nil {
					stamp := e.sampleAt(channel, i).stamp
					row = append(row, parquet.Int64Value(stamp).Level(0, 0, col))
					continue
				}
				rep := 0
				definition := 0
				if e.features[key].Shape[0] > 1 {
					definition = 1
				}
				for _, c := range e.channels {
					if c.column() != key {
						continue
					}
					sample := e.sampleAt(c, i)
					if sample.encoded != "" {
						encodedBytes += len(sample.encoded)
						if encodedBytes > 96<<20 {
							return nil, errLimit
						}
						row = append(row, parquet.ByteArrayValue([]byte(sample.encoded)).Level(0, 0, col))
					}
					for _, v := range sample.Values {
						if math.Abs(v) > math.MaxFloat32 {
							return nil, errSample
						}
						row = append(row, parquet.FloatValue(float32(v)).Level(rep, definition, col))
						rep = 1
					}
				}
			}
		}
		e.observe(columns, row)
		if _, err := w.WriteRows([]parquet.Row{row}); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
