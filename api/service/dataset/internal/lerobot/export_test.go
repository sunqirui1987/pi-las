// 本文件使用内存生成的 Parquet 索引验证校对列写回后仍可按 LeRobot 解析。
package lerobot

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/parquet-go/parquet-go"
)

// TestAnnotatedIndex 往返两轮以覆盖首次添加和再次替换，保留原始列和机位时间。
func TestAnnotatedIndex(t *testing.T) {
	// sourceRow 包含写回时必须原样保留的基础列和机位时间。
	type sourceRow struct {
		Tasks  []string `parquet:"tasks,list"`
		Index  int64    `parquet:"episode_index"`
		Length int64    `parquet:"length"`
		From   float64  `parquet:"videos/cam/from_timestamp"`
		To     float64  `parquet:"videos/cam/to_timestamp"`
	}
	rows := []sourceRow{
		{Tasks: []string{"拾取", "移动"}, Index: 0, Length: 72, From: 0, To: 6},
		{Tasks: []string{"放置"}, Index: 1, Length: 72, From: 6, To: 12},
	}
	var source bytes.Buffer
	if err := parquet.Write(&source, rows); err != nil {
		t.Fatal(err)
	}
	body := source.Bytes()
	labels := map[int64]Labels{
		0: {Actions: []ActionSegment{{Start: 0, End: 1, Skill: "Pick", Description: "拾取"}}, Annotations: []Annotation{{ID: "step", Text: "示例", Field: "action"}}},
		1: {Actions: []ActionSegment{}, Annotations: []Annotation{}},
	}
	for range 2 {
		var err error
		body, err = AnnotatedIndex(t.Context(), body, labels)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		err = visitParquet(t.Context(), body, 2, func(c parquetColumns, row parquet.Row) error {
			index := c.integer(row, "episode_index")
			want := rows[count]
			if index != want.Index || c.integer(row, "length") != want.Length {
				t.Fatal("索引基础列丢失")
			}
			if c.number(row, "videos/cam/from_timestamp") != want.From || c.number(row, "videos/cam/to_timestamp") != want.To {
				t.Fatal("机位时间被修改")
			}
			if !reflect.DeepEqual(episodeTaskLabels(c, row), want.Tasks) {
				t.Fatal("任务列表被修改")
			}
			count++
			annotations, err := readAnnotations(c, row)
			if err != nil {
				return err
			}
			actions, err := readActionSegments(c, row, want.To-want.From)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(actions, labels[index].Actions) || !reflect.DeepEqual(annotations, labels[index].Annotations) {
				t.Fatal("标注与输入不符")
			}
			return nil
		})
		if err != nil || count != 2 {
			t.Fatalf("重读失败 %v", err)
		}
	}
}
