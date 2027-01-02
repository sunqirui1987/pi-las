// 本文件检查视频示范在没有状态和动作向量时仍可按原始帧查看任务、评分和事件。
package lerobot

import (
	"bytes"
	"context"
	"testing"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/storage"
)

type previewTable []byte

func (table previewTable) ReadSmall(context.Context, string, storage.Location, storage.Object, int64) ([]byte, error) {
	return table, nil
}

// TestFrameDetails 从共享分片的中间读取，确保任务与窗口偏移相同，事件只在发生帧显示。
func TestFrameDetails(t *testing.T) {
	type event struct {
		Role    string `parquet:"role"`
		Content string `parquet:"content"`
	}
	type frame struct {
		Episode int64   `parquet:"episode_index"`
		Frame   int64   `parquet:"frame_index"`
		Index   int64   `parquet:"index"`
		Stamp   float32 `parquet:"timestamp"`
		Task    int64   `parquet:"task_index"`
		Grasp   float32 `parquet:"annotation.grasp_hand"`
		Events  []event `parquet:"language_events,list"`
	}
	var buf bytes.Buffer
	if err := parquet.Write(&buf, []frame{
		{0, 0, 0, 0, 0, 0, nil},
		{1, 0, 1, 0, 0, 0, nil},
		{1, 1, 2, 0.5, 1, 0, []event{{"user", "现在开盖"}}},
		{1, 2, 3, 1, 0, 1, nil},
	}); err != nil {
		t.Fatal(err)
	}
	features := map[string]feature{
		"observation.images.front": {Type: "video", Shape: []int{64, 64, 3}},
		"annotation.grasp_hand":    {Type: "float32", Shape: []int{1}},
		eventsKey:                  {Type: "language", Shape: []int{1}},
	}
	r := Record{
		Episode:    Episode{Index: 1, Length: 3, FPS: 2, TrajectoryWindow: trajectoryWindow(features)},
		shardStart: 1, frameStart: 1, shardLength: 4, taskNames: []string{"靠近", "开盖"}, features: features,
	}
	got, err := r.ReadTrajectory(t.Context(), previewTable(buf.Bytes()), "test", storage.Location{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.FirstIndex != 2 || len(got.TaskIndices) != 2 || got.Tasks[got.TaskIndices[0]] != "开盖" || got.Tasks[got.TaskIndices[1]] != "靠近" || got.Features == nil {
		t.Fatal("索引或总任务错位", got)
	}
	if len(got.Events) != 1 || len(got.Events[1]) != 1 || got.Events[1][0].Content == nil || *got.Events[1][0].Content != "现在开盖" {
		t.Fatal("事件错位", got.Events)
	}
	annotations := got.Annotations["annotation.grasp_hand"]
	if len(annotations) != 2 || annotations[1] != 0 || annotations[2] != 1 || got.Schema["observation.images.front"].Type != "video" {
		t.Fatal("原始特征不完整", got)
	}
}
