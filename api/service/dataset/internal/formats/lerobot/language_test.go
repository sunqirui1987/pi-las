// 本文件验证官方持续语言列表与平台可编辑动作区间之间的读写约束。
package lerobot

import (
	"bytes"
	"testing"

	"github.com/parquet-go/parquet-go"
)

// TestLanguageRoundTrip 同一示范广播完整指令，清空后不能从旧帧表复活指令。
func TestLanguageRoundTrip(t *testing.T) {
	type frame struct {
		Episode int64   `parquet:"episode_index"`
		Frame   int64   `parquet:"frame_index"`
		Action  float32 `parquet:"action"`
	}
	var data bytes.Buffer
	if err := parquet.Write(&data, []frame{{0, 0, 1}, {0, 1, 2}, {0, 2, 3}, {1, 0, 4}}); err != nil {
		t.Fatal(err)
	}
	steps := []ActionSegment{
		{Start: 0, End: 0.1, Subtask: "接近"},
		{Start: 0.2, End: 0.3, Subtask: "夹取"},
	}
	body := data.Bytes()
	for _, count := range []int{2, 0} {
		labels := map[int64]Labels{
			0: {Actions: steps[:count], FPS: 10, Length: 3},
			1: {FPS: 10, Length: 1},
		}
		var err error
		body, err = AnnotatedFrames(t.Context(), body, labels)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		err = visitParquet(t.Context(), body, 4, func(cols parquetColumns, row parquet.Row) error {
			items, err := instructions(cols, row, persistentKey)
			if err != nil {
				return err
			}
			want := count
			if n == 3 {
				want = 0
			}
			n++
			if len(items) != want || cols.number(row, "action") != float64(n) {
				t.Fatal("持续指令或数值动作与预期不符")
			}
			ep := Episode{FPS: 10, Length: 3, ActionSegments: steps[:want]}
			if err := reconcileSubtasks(&ep, items); err != nil {
				return err
			}
			if want > 0 && reconcileSubtasks(&Episode{FPS: 10, Length: 3, ActionSegments: steps[:1]}, items) == nil {
				t.Fatal("冲突的动作扩展不能静默覆盖官方指令")
			}
			return nil
		})
		if err != nil || n != 4 {
			t.Fatal("帧表回读失败", err)
		}
	}
}

// TestSparseScoreIndex 评分可以只覆盖部分帧，两个编号必须同时匹配。
func TestSparseScoreIndex(t *testing.T) {
	type score struct {
		Episode int64 `parquet:"episode_index"`
		Frame   int64 `parquet:"frame_index"`
		Index   int64 `parquet:"index"`
	}
	records := []Record{{Episode: Episode{Length: 3}}, {frameStart: 3, Episode: Episode{Index: 1, Length: 3}}}
	for i, rows := range [][]score{{{1, 1, 4}, {0, 1, 1}}, {{1, 1, 1}}, {{1, 1, 4}, {1, 1, 4}}, {{0, 3, 3}}} {
		var buf bytes.Buffer
		if err := parquet.Write(&buf, rows); err != nil {
			t.Fatal(err)
		}
		if (ValidateScores(t.Context(), records, buf.Bytes()) == nil) != (i == 0) {
			t.Fatal("评分索引校验结果错误", i)
		}
	}
}
