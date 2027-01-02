// 本文件验证观测的字节序、轴序、像素排列与转换失败时的原子输出。
package lerobot

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"strconv"
	"testing"

	"github.com/parquet-go/parquet-go"
)

// TestStampedObservations 采用大端封装，坐标系字符串后对齐到八字节，协方差不应混入观测。
func TestStampedObservations(t *testing.T) {
	for _, tc := range []struct {
		kind string
		axes []string
	}{
		{"geometry_msgs/msg/WrenchStamped", []string{"force.x", "force.y", "force.z", "torque.x", "torque.y", "torque.z"}},
		{"geometry_msgs/msg/PoseStamped", []string{"x", "y", "z", "qx", "qy", "qz", "qw"}},
		{"sensor_msgs/msg/Imu", []string{"qx", "qy", "qz", "qw", "wx", "wy", "wz", "ax", "ay", "az"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			body := make([]byte, 20)
			binary.BigEndian.PutUint32(body[12:], 2)
			body[16] = 'x'
			var want []float64
			for i := range tc.axes {
				value := float64(i) + 0.25
				want = append(want, value)
				body = binary.BigEndian.AppendUint64(body, math.Float64bits(value))
				if tc.kind == "sensor_msgs/msg/Imu" && (i == 3 || i == 6 || i == 9) {
					body = append(body, make([]byte, 72)...)
				}
			}
			sample, err := Decode(tc.kind, base64.StdEncoding.EncodeToString(body))
			if err != nil || !slices.Equal(sample.Names, tc.axes) || !slices.Equal(sample.Values, want) {
				t.Fatal("观测数值或轴序不一致")
			}
			if _, err := Decode(tc.kind, base64.StdEncoding.EncodeToString(body[:len(body)-1])); !errors.Is(err, errSample) {
				t.Fatal("末字段截断仍通过")
			}
		})
	}
}

// TestCameraPixels 验证行填充、透明度和通道顺序不会改变输出颜色。
func TestCameraPixels(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 1, G: 2, B: 3, A: 255})
	img.SetRGBA(0, 1, color.RGBA{R: 4, G: 5, B: 6, A: 255})
	var compressed bytes.Buffer
	if err := png.Encode(&compressed, img); err != nil {
		t.Fatal(err)
	}
	for _, p := range []picture{
		{width: 1, height: 2, stride: 4, encoding: "rgb8", data: []byte{1, 2, 3, 0, 4, 5, 6, 0}},
		{width: 1, height: 2, stride: 4, encoding: "bgra8", data: []byte{3, 2, 1, 0, 6, 5, 4, 0}},
		{width: 1, height: 2, data: compressed.Bytes()},
	} {
		pixels, err := p.rgb()
		if err != nil || !bytes.Equal(pixels, []byte{1, 2, 3, 4, 5, 6}) || p.pixelFormat() != "yuv444p" {
			t.Fatalf("像素或奇数尺寸的采样格式错误 %q", p.encoding)
		}
	}
	broken := &picture{width: 2, height: 2, data: compressed.Bytes()}
	camera := &Channel{Key: "camera", Hz: 1}
	if err := camera.Add(0, Sample{image: broken}); err != nil {
		t.Fatal(err)
	}
	if err := camera.Add(1, Sample{image: &picture{width: 1, height: 2}}); !errors.Is(err, errSample) {
		t.Fatal("同一通道接受了不同分辨率")
	}
	files, err := Build(t.Context(), "arm", "尺寸校验", []*Channel{camera})
	if !errors.Is(err, errSample) || files != nil {
		t.Fatal("压缩图像与声明尺寸不符时不得发布")
	}
}

// TestOpaqueObservation 未知类型须原样入列，取消不得返回只有索引的半成品。
func TestOpaqueObservation(t *testing.T) {
	const data = "AAEAAAECAwQ="
	const kind = "example/msg/Opaque"
	sample, err := Decode(kind, data)
	if err != nil {
		t.Fatal(err)
	}
	channel := &Channel{Key: "raw", Hz: 1}
	if err := channel.Add(0, sample); err != nil {
		t.Fatal(err)
	}
	files, err := Build(t.Context(), "arm", "原始观测", []*Channel{channel})
	if err != nil {
		t.Fatal(err)
	}
	body := files["data/chunk-000/file-000.parquet"]
	rows, err := parquet.Read[struct {
		Raw string `parquet:"observation.cdr.raw"`
	}](bytes.NewReader(body), int64(len(body)))
	if err != nil || len(rows) != 1 || rows[0].Raw != data {
		t.Fatal("原始消息没有完整保留")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if files, err := Build(ctx, "arm", "取消", []*Channel{channel}); files != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("转换取消后仍交付文件或丢失取消原因")
	}
}

// TestObservationLimits 在构建前拒绝非有限值、过多轴和过多帧，避免生成超大文件。
func TestObservationLimits(t *testing.T) {
	channel := &Channel{Key: "sensor", Hz: 1000}
	for _, sample := range []Sample{
		{},
		{Names: []string{"v"}, Values: []float64{math.NaN()}},
		{Names: []string{"v"}, Values: []float64{math.Inf(1)}},
	} {
		if !errors.Is(channel.Add(0, sample), errSample) {
			t.Fatal("接受了无效数值")
		}
	}
	if _, err := align([]*Channel{channel}); !errors.Is(err, errSample) {
		t.Fatal("空通道不能参与对齐")
	}
	for _, tc := range []struct {
		width   int
		seconds int64
	}{
		{1, 101},
		{4097, 1},
		{2000, 10},
	} {
		c := &Channel{Key: "sensor", Hz: 1000}
		sample := Sample{Names: make([]string, tc.width), Values: make([]float64, tc.width)}
		for i := range sample.Names {
			sample.Names[i] = "axis_" + strconv.Itoa(i)
		}
		for _, stamp := range []int64{0, tc.seconds * 1e9} {
			if err := c.Add(stamp, sample); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := align([]*Channel{c}); !errors.Is(err, errLimit) {
			t.Fatalf("未拦截超限录制 %v", tc)
		}
	}
}
