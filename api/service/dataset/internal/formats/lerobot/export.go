// 本文件在原 Episode 索引上写入标注列，不改动媒体时间、任务号、向量或轨迹。
package lerobot

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/parquet-go/parquet-go"
)

// Annotation 保存算子输出及其在工作流中的稳定标识。
type Annotation struct {
	CameraKey  string `json:"camera_key,omitempty"`
	ValueType  string `json:"value_type,omitempty"`
	Semantic   string `json:"semantic,omitempty"`
	ID         string `json:"id"`
	Node       string `json:"node"`
	Field      string `json:"field"`
	Text       string `json:"text"`
	Kind       string `json:"kind,omitempty"`
	OperatorID string `json:"operator_id,omitempty"`
}

// Labels 用于写回同一行的动作轨道及全部输出字段。
type Labels struct {
	FPS         float64
	Length      int64
	Actions     []ActionSegment
	Annotations []Annotation
}

const annotationColumn = "pi_las/annotations"

// readAnnotations 只接收有界且 ID 唯一的标注，不信任外部提供的字段身份。
func readAnnotations(columns parquetColumns, row parquet.Row) ([]Annotation, error) {
	if _, ok := columns[annotationColumn]; !ok {
		return nil, nil
	}
	values := columns.values(row, annotationColumn)
	invalid := invalidDataset("Episode 标注列无效")
	if len(values) != 1 || values[0].Kind() != parquet.ByteArray || len(values[0].ByteArray()) > 8<<20 {
		return nil, invalid
	}
	var items []Annotation
	if json.Unmarshal(values[0].ByteArray(), &items) != nil || len(items) > 64 {
		return nil, invalid
	}
	unique := make(map[string]bool)
	for _, entry := range items {
		if entry.ID == "" || len(entry.ID) > 256 || unique[entry.ID] || len(entry.Text) > 64<<10 || len(entry.Field) > 128 || len(entry.Node) > 512 {
			return nil, invalid
		}
		unique[entry.ID] = true
	}
	return items, nil
}

// AnnotatedIndex 保留原始列类型及嵌套层级，按新模式重排叶列。只允许替换平台拥有的两列。
func AnnotatedIndex(ctx context.Context, body []byte, labels map[int64]Labels) ([]byte, error) {
	file, err := openTable(body)
	if err != nil {
		return nil, invalidDataset("无法读取待导出的分片")
	}
	group := parquet.Group{}
	for _, f := range file.Schema().Fields() {
		group[f.Name()] = f
	}
	group[actionSegmentsColumn] = parquet.String()
	group[annotationColumn] = parquet.String()
	schema := parquet.NewSchema(file.Schema().Name(), group)
	order := schema.Columns()
	from := make([]int, len(order))
	for i, path := range order {
		if path[0] == actionSegmentsColumn || path[0] == annotationColumn {
			continue
		}
		leaf, found := file.Schema().Lookup(path...)
		if !found {
			return nil, invalidDataset("索引列无法匹配")
		}
		from[i] = leaf.ColumnIndex
	}
	var buf bytes.Buffer
	writer := parquet.NewWriter(&buf, schema)
	err = visitParquet(ctx, body, int64(len(labels)), func(columns parquetColumns, row parquet.Row) error {
		label, ok := labels[columns.integer(row, "episode_index")]
		if !ok {
			return invalidDataset("待导出分片包含未登记的 Episode")
		}
		if label.Actions == nil {
			label.Actions = []ActionSegment{}
		}
		if label.Annotations == nil {
			label.Annotations = []Annotation{}
		}
		fields := make([][]parquet.Value, len(file.Schema().Columns()))
		row.Range(func(i int, values []parquet.Value) bool {
			fields[i] = values
			return true
		})
		out := make(parquet.Row, 0, len(row)+2)
		for i, path := range order {
			if path[0] == actionSegmentsColumn || path[0] == annotationColumn {
				var value any = label.Actions
				if path[0] == annotationColumn {
					value = label.Annotations
				}
				encoded, err := json.Marshal(value)
				if err != nil {
					return err
				}
				out = append(out, parquet.ByteArrayValue(encoded).Level(0, 0, i))
				continue
			}
			for _, v := range fields[from[i]] {
				out = append(out, v.Level(v.RepetitionLevel(), v.DefinitionLevel(), i))
			}
		}
		if _, err := writer.WriteRows([]parquet.Row{out}); err != nil {
			return invalidDataset("写入 Episode 索引失败")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if writer.Close() != nil || buf.Len() > maxIndexBytes {
		return nil, invalidDataset("导出分片无效或超过大小限制")
	}
	return buf.Bytes(), nil
}

// AnnotatedInfo 只新增持续语言声明，原始工具、视频和扩展特征原样保留。
func AnnotatedInfo(body []byte, labels map[int64]Labels) ([]byte, error) {
	if !HasSubtasks(labels) {
		return body, nil
	}
	var info map[string]json.RawMessage
	var features map[string]json.RawMessage
	if json.Unmarshal(body, &info) != nil || json.Unmarshal(info["features"], &features) != nil || features == nil {
		return nil, invalidDataset("无法更新特征声明")
	}
	if _, ok := features[persistentKey]; ok {
		return body, nil
	}
	features[persistentKey] = json.RawMessage(`{"dtype":"language","shape":[1],"names":null}`)
	encoded, err := json.Marshal(features)
	if err != nil {
		return nil, err
	}
	info["features"] = encoded
	return json.Marshal(info)
}
