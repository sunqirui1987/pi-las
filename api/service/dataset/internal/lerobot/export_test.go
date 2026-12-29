// 本文件使用标准录制的真实索引验证校对列写回后仍可按 LeRobot 解析。
package lerobot

import (
	"os"
	"reflect"
	"testing"

	"github.com/parquet-go/parquet-go"
)

// TestAnnotatedIndex 往返两轮以覆盖首次添加和再次替换，保留原始列和机位时间。
func TestAnnotatedIndex(t *testing.T) {
	body, err := os.ReadFile("../../../../router/testdata/embodied-caption-demo/meta/episodes/chunk-000/file-000.parquet")
	if err != nil {
		t.Fatal(err)
	}
	labels := map[int64]Labels{
		0: {Actions: []ActionSegment{{Start: 0, End: 1, Skill: "Pick", Description: "拾取"}}, Annotations: []Annotation{{ID: "step", Text: "示例", Field: "action"}}},
		1: {Actions: []ActionSegment{}, Annotations: []Annotation{}},
	}
	for range 2 {
		body, err = AnnotatedIndex(t.Context(), body, labels)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		err = visitParquet(t.Context(), body, 2, func(c parquetColumns, row parquet.Row) error {
			index := c.integer(row, "episode_index")
			if index != int64(count) || c.integer(row, "length") != 72 {
				t.Fatal("索引基础列丢失")
			}
			count++
			annotations, err := readAnnotations(c, row)
			if err != nil {
				return err
			}
			actions, err := readActionSegments(c, row, 6)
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
