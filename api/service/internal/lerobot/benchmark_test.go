package lerobot

import (
	"fmt"
	"testing"
)

// BenchmarkBuildEpisode 在内存中生成 LeRobot V3 文件，样本准备不计时。
func BenchmarkBuildEpisode(b *testing.B) {
	for _, frames := range []int{300, 3000} {
		b.Run(fmt.Sprintf("%d_frames", frames), func(b *testing.B) {
			channels := []*Channel{
				{Key: "joints", Hz: 30},
				{Key: "target", Hz: 30, Action: true},
			}
			names := []string{"pan", "lift", "elbow", "wrist", "roll", "gripper"}
			for i := range frames {
				stamp := int64(i) * 1e9 / 30
				for j, c := range channels {
					v := float64((i+j)%60) / 60
					s := Sample{Names: names, Values: []float64{v, -v, v / 2, 1 - v, v / 4, 0.5}}
					if err := c.Add(stamp, s); err != nil {
						b.Fatal(err)
					}
				}
			}
			ctx := b.Context()
			for b.Loop() {
				if _, err := Build(ctx, "arm", "pick", channels); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
