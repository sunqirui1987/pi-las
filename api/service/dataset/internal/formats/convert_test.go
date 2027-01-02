// 本文件检查跨分片消息合并时的时间、类型和资源边界。
package formats

import (
	"context"
	"errors"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/rosbag2"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestRecordingChannels 检查采样率来自真实时钟，缺失消息和有歧义的列均不能发布。
func TestRecordingChannels(t *testing.T) {
	const kind = "std_msgs/msg/Float32"
	body := []byte{0, 1, 0, 0, 0, 0, 0, 0}
	var streams recording
	for _, stamp := range []int64{100000000, 0} {
		if err := streams.add("/arm/force", kind, stamp, body); err != nil {
			t.Fatal(err)
		}
	}
	channels, err := streams.channels(t.Context(), Report{})
	if err != nil || len(channels) != 1 || channels[0].Key != "arm_force" || channels[0].Hz != 10 {
		t.Fatalf("乱序分片应按录制时钟合并 %v", err)
	}
	if channels[0].Action {
		t.Fatal("未声明的观测不得推断为控制命令")
	}
	streams.actions = map[string]bool{"/arm/unknown": true}
	if _, err := streams.channels(t.Context(), Report{}); err == nil {
		t.Fatal("指定了不存在的控制话题")
	}
	streams.actions = map[string]bool{"/arm/force": true}
	control, err := streams.channels(t.Context(), Report{})
	if err != nil || len(control) != 1 || !control[0].Action {
		t.Fatal("显式控制话题未按动作读取", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := streams.channels(ctx, Report{}); !errors.Is(err, context.Canceled) {
		t.Fatal("取消读取后仍继续解码")
	}
	// 声明了话题时，应完整匹配集合和序列化格式。
	topic := rosbag2.Topic{Name: "/arm/force", Type: kind, Samples: 2, Encoding: "other"}
	if _, err := streams.channels(t.Context(), Report{Topics: []rosbag2.Topic{topic}}); err == nil {
		t.Fatal("清单声明非 CDR 不可运行")
	}
	topic.Encoding = "cdr"
	if _, err := streams.channels(t.Context(), Report{Topics: []rosbag2.Topic{topic, topic}}); err == nil {
		t.Fatal("重复声明的话题不能作为完整清单")
	}
	wrong := int64(3)
	if _, err := streams.channels(t.Context(), Report{Messages: &wrong}); err == nil {
		t.Fatal("缺失消息时不能发布")
	}
	if err := streams.add("/arm/force", "std_msgs/msg/Float64", 200000000, body); err == nil {
		t.Fatal("同一话题不得改变消息类型")
	}
	for _, stamp := range []int64{0, 100000000} {
		if err := streams.add("/arm_force", kind, stamp, body); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := streams.channels(t.Context(), Report{}); err == nil {
		t.Fatal("两个不同话题不可写入同一特征")
	}
}

// TestRecordingBounds 读取正文前拒绝超限原件，同一时刻的重复消息不能生成时间轴。
func TestRecordingBounds(t *testing.T) {
	report := Report{Format: "MCAP", Containers: []ContainerFile{{Name: "one.mcap"}}}
	objects := []storage.Object{{Key: "one.mcap", Size: MaxInputBytes + 1}}
	if _, err := Inspect(t.Context(), nil, "", storage.Location{}, objects); err == nil {
		t.Fatal("预检不应接受超限原件")
	}
	var budget containerBudget
	if budget.reserve(MaxInputBytes-1) != nil || budget.reserve(1) != nil || budget.reserve(1) == nil {
		t.Fatal("累计转换预算应包含边界值并拒绝超限分片")
	}
	if _, err := Convert(t.Context(), nil, "", storage.Location{}, report, objects); err == nil {
		t.Fatal("超限录制应在读取前被拒绝")
	}
	var streams recording
	for range 2 {
		if err := streams.add("/force", "std_msgs/msg/Float32", 100, []byte{0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := streams.channels(t.Context(), Report{}); err == nil {
		t.Fatal("同一时刻的消息不能推导采样率")
	}
}
