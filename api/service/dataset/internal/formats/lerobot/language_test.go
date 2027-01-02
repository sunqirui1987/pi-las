// 本文件验证官方持续语言列表与平台可编辑动作区间之间的读写约束。
package lerobot

import (
	"bytes"
	"math"
	"testing"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestLanguageRoundTrip 同一示范广播完整指令，清空后不能从旧帧表复活指令。
func TestLanguageRoundTrip(t *testing.T) {
	type frame struct {
		Episode int64   `parquet:"episode_index"`
		Frame   int64   `parquet:"frame_index"`
		Time    float32 `parquet:"timestamp"`
		Action  float32 `parquet:"action"`
	}
	var data bytes.Buffer
	stamp := math.Nextafter32(0.1, 0)
	if err := parquet.Write(&data, []frame{{0, 0, 0, 1}, {0, 1, stamp, 2}, {0, 2, 0.2, 3}, {1, 0, 0, 4}}); err != nil {
		t.Fatal(err)
	}
	at := 0.1
	steps := []ActionSegment{
		{Start: 0, End: 0.1, Subtask: "接近"},
		{Start: 0.2, SubtaskStart: &at, End: 0.3, Subtask: "夹取"},
	}
	body := data.Bytes()
	for _, count := range []int{2, 2, 0} {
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
			if want > 0 && items[1].start != float64(stamp) {
				t.Fatal("未使用原帧时间")
			}
			ep := Episode{FPS: 10, Length: 3, ActionSegments: steps[:want]}
			if err := reconcileSubtasks(&ep, items); err != nil {
				return err
			}
			native := Episode{FPS: 10, Length: 3}
			if err := reconcileSubtasks(&native, items); err != nil || len(native.ActionSegments) != want {
				t.Fatal("原生指令回读失败", err)
			}
			for i, actual := range native.ActionSegments {
				if actual.Skill != "" || actual.Description != "" || actual.Subtask != steps[i].Subtask {
					t.Fatal("原生指令被补写动作名称或说明")
				}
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

// TestPreviewScores 评分沿用原帧号，不能跨示范、跨窗口或延续到没有评分的帧。
func TestPreviewScores(t *testing.T) {
	type score struct {
		Episode int64   `parquet:"episode_index"`
		Frame   int64   `parquet:"frame_index"`
		Index   int64   `parquet:"index"`
		Quality float32 `parquet:"quality"`
		Errors  int32   `parquet:"errors"`
	}
	var data bytes.Buffer
	if err := parquet.Write(&data, []score{{0, 1, 1, 1, 1}, {1, 0, 3, 1, 1}, {1, 1, 4, 0.875, 0}}); err != nil {
		t.Fatal(err)
	}
	r := Record{frameStart: 3, Episode: Episode{Index: 1, Length: 3}}
	window := Trajectory{Start: 1, Timestamps: []float32{1, 2}, Scores: make(map[int]map[string]map[string]float64)}
	if err := r.addScores(t.Context(), &window, "demo", data.Bytes()); err != nil {
		t.Fatal(err)
	}
	values := window.Scores[1]["demo"]
	if len(window.Scores) != 1 || len(values) != 2 || values["quality"] != 0.875 || values["errors"] != 0 {
		t.Fatal("评分未对齐", window.Scores)
	}
}

// TestNativeInstructionClock 先导出再导入，真实起点比名义帧时刻晚一个 float32 单位也不推迟生效。
func TestNativeInstructionClock(t *testing.T) {
	type frame struct {
		Episode int64   `parquet:"episode_index"`
		Frame   int64   `parquet:"frame_index"`
		Time    float32 `parquet:"timestamp"`
	}
	var raw bytes.Buffer
	if err := parquet.Write(&raw, []frame{{0, 0, 0}, {0, 1, math.Nextafter32(0.1, 1)}, {0, 2, 0.2}}); err != nil {
		t.Fatal(err)
	}
	at := 0.1
	steps := []ActionSegment{{Start: 0.2, End: 0.3, SubtaskStart: &at, Subtask: "向右移动杯子"}}
	body, err := AnnotatedFrames(t.Context(), raw.Bytes(), map[int64]Labels{0: {FPS: 10, Length: 3, Actions: steps}})
	if err != nil {
		t.Fatal(err)
	}
	for _, track := range [][]ActionSegment{nil, steps} {
		records := []Record{{Episode: Episode{Length: 3, FPS: 10, ActionSegments: track}, shardLength: 3}}
		if err := readLanguage(t.Context(), previewTable(body), "", storage.Location{}, records); err != nil {
			t.Fatal(err)
		}
		got := records[0].Episode.ActionSegments
		if len(got) != 1 || got[0].InstructionStart() != at || (track != nil && got[0].Start != 0.2) {
			t.Fatal("生效帧漂移或改写了动作起点", got)
		}
	}
}
