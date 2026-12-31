// 本文件用固定 CDR 样本验证关节、控制指令、统计和时间对齐，不依赖在线发射器。
package lerobot

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/parquet-go/parquet-go"
)

// TestJointActionColumns 读取标准 JointState 并验证动作来源和单轴 SDK 标量布局。
func TestJointActionColumns(t *testing.T) {
	const encoded = "AAEAAKYaNWvN7SMAAQAAAAAAAAACAAAACQAAAHNob3VsZGVyAAAAAAYAAABlbGJvdwAAAAIAAAAAAAAAMzMzMzMz0z9mZmZmZmbyPwAAAAACAAAAAAAAAAAAAAAAAAAAAAAAAA=="
	sample, err := Decode("sensor_msgs/msg/JointState", encoded)
	if err != nil || len(sample.Values) != 4 || sample.Names[0] != "position.shoulder" {
		t.Fatal("关节字段解码失败")
	}
	state := &Channel{Key: "joints", Hz: 2}
	command := &Channel{Key: "gripper", Hz: 1, Action: true}
	for i := range 2 {
		stamp := int64(i) * 1000000000
		if err := state.Add(stamp, sample); err != nil {
			t.Fatal(err)
		}
		if err := command.Add(stamp, Sample{Names: []string{"position"}, Values: []float64{float64(i + 1)}}); err != nil {
			t.Fatal(err)
		}
	}
	files, err := Build(t.Context(), "arm", "抓取", []*Channel{state, command})
	if err != nil {
		t.Fatal(err)
	}
	data := files["data/chunk-000/file-000.parquet"]
	frames, err := parquet.Read[struct {
		State  []float32 `parquet:"observation.state,list"`
		Action float32   `parquet:"action"`
	}](bytes.NewReader(data), int64(len(data)))
	if err != nil || len(frames) != 3 || frames[0].State[1] != 1.15 || frames[1].Action != 1 || frames[2].Action != 2 {
		t.Fatal("状态、指令或最近帧对齐不正确")
	}
	var stats map[string]statistics[float64]
	if json.Unmarshal(files["meta/stats.json"], &stats) != nil || stats["action"].Count[0] != 3 || stats["action"].Max[0] != 2 {
		t.Fatal("归一化统计与写入值不符")
	}
}

// TestRejectInvalidSamples 验证损坏消息、轴名变化、时间中断都不能生成半成品。
func TestRejectInvalidSamples(t *testing.T) {
	for _, kind := range []string{"sensor_msgs/msg/JointState", "sensor_msgs/msg/Image", "sensor_msgs/msg/CompressedImage", "geometry_msgs/msg/Twist", "std_msgs/msg/Float64"} {
		if _, err := Decode(kind, "AAEAAA=="); err == nil {
			t.Fatalf("错误接收截断的 %s", kind)
		}
	}
	a := &Channel{Key: "a", Hz: 10}
	b := &Channel{Key: "b", Hz: 10}
	sample := Sample{Names: []string{"axis"}, Values: []float64{1}}
	if err := a.Add(0, sample); err != nil {
		t.Fatal(err)
	}
	if err := a.Add(1, Sample{Names: []string{"other"}, Values: []float64{2}}); err == nil {
		t.Fatal("未拒绝变更轴名称")
	}
	if err := b.Add(1000000000, sample); err != nil {
		t.Fatal(err)
	}
	files, err := Build(t.Context(), "arm", "测试", []*Channel{a, b})
	if err == nil || files != nil {
		t.Fatal("无共同时间区间时不应生成文件")
	}
}

// TestNoSharedClock 即使间隔小于一帧，无交集的通道也不能拼接成训练样本。
func TestNoSharedClock(t *testing.T) {
	var channels []*Channel
	for key, start := range map[string]int64{"a": 0, "b": 150000000} {
		c := &Channel{Key: key, Hz: 10}
		for _, stamp := range []int64{start, start + 100000000} {
			if err := c.Add(stamp, Sample{Names: []string{"force"}, Values: []float64{1}}); err != nil {
				t.Fatal(err)
			}
		}
		channels = append(channels, c)
	}
	if _, err := Build(t.Context(), "arm", "test", channels); err == nil {
		t.Fatal("无交集的通道不得生成帧")
	}
}
