// 本文件解码 ROS 2 CDR1 的常用观测类型，按封装头后的偏移处理字节序和对齐。
package lerobot

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"unicode/utf8"
)

// decoder 遇到越界后停止前进，由消息入口统一拒绝整条样本。
type decoder struct {
	body   []byte
	order  binary.ByteOrder
	offset int
	failed bool
}

// take 按 CDR 字段的自然对齐读取指定字节数。
func (d *decoder) take(size, alignment int) []byte {
	start := (d.offset + alignment - 1) & -alignment
	if d.failed || size < 0 || start > len(d.body)-size {
		d.failed = true
		return nil
	}
	d.offset = start + size
	return d.body[start:d.offset]
}

// word 读取四字节长度或整数。
func (d *decoder) word() int {
	b := d.take(4, 4)
	if b == nil {
		return 0
	}
	return int(d.order.Uint32(b))
}

// number 解出双精度观测，非有限值由通道统一拒绝。
func (d *decoder) number() float64 {
	b := d.take(8, 8)
	if b == nil {
		return 0
	}
	return math.Float64frombits(d.order.Uint64(b))
}

// text 去掉 ROS 字符串结尾的零字节。
func (d *decoder) text() string {
	b := d.take(d.word(), 1)
	if len(b) == 0 || b[len(b)-1] != 0 || !utf8.Valid(b[:len(b)-1]) {
		d.failed = true
		return ""
	}
	return string(b[:len(b)-1])
}

// header 跳过 ROS 时间和参考坐标，帧对齐沿用采集器单调时钟。
func (d *decoder) header() {
	d.take(8, 4)
	d.text()
}

// joints 固定各关节的名称和轴序，省略空的速度或力矩向量。
func (d *decoder) joints(s *Sample) {
	d.header()
	n := d.word()
	if n > 1024 {
		d.failed = true
		return
	}
	names := make([]string, n)
	for i := range names {
		names[i] = d.text()
		if len(names[i]) > 128 {
			d.failed = true
			return
		}
	}
	for _, group := range []string{"position", "velocity", "effort"} {
		count := d.word()
		if count > 1024 || n != 0 && count != 0 && count != n {
			d.failed = true
			return
		}
		for i := range count {
			name := fmt.Sprint(i)
			if n != 0 && names[i] != "" {
				name = names[i]
			}
			s.Names = append(s.Names, group+"."+name)
			s.Values = append(s.Values, d.number())
		}
	}
	if len(s.Values) == 0 {
		d.failed = true
	}
}

// picture 保存单张有界图像，压缩图像仅在编码该帧时展开。
type picture struct {
	width, height, stride int
	encoding              string
	data                  []byte
}

// camera 拒绝非法步长、超大像素数以及不支持的深度图编码。
func (d *decoder) camera(compressed bool) *picture {
	d.header()
	p := &picture{}
	if compressed {
		d.text()
		p.data = d.take(d.word(), 1)
		config, _, err := image.DecodeConfig(bytes.NewReader(p.data))
		if err != nil {
			d.failed = true
		}
		p.width = config.Width
		p.height = config.Height
	} else {
		p.height = d.word()
		p.width = d.word()
		p.encoding = d.text()
		d.take(1, 1)
		p.stride = d.word()
		p.data = d.take(d.word(), 1)
		channels := map[string]int{"mono8": 1, "8UC1": 1, "rgb8": 3, "bgr8": 3, "rgba8": 4, "bgra8": 4}[p.encoding]
		if channels == 0 || p.stride < channels*p.width || len(p.data) != p.height*p.stride {
			d.failed = true
		}
	}
	if p.width <= 0 || p.height <= 0 || p.width > 8192 || p.height > 8192 || p.width*p.height > 16<<20 {
		d.failed = true
	}
	return p
}

// Decode 将已知类型解析为真实数值或相机，其他类型按独立字符串特征保存原始 CDR。
func Decode(kind, encoded string) (Sample, error) {
	body, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(body) < 4 || body[0] != 0 || body[1] > 1 {
		return Sample{}, errSample
	}
	d := decoder{body: body[4:], order: binary.LittleEndian}
	if body[1] == 0 {
		d.order = binary.BigEndian
	}
	var s Sample
	switch kind {
	case "sensor_msgs/msg/JointState":
		d.joints(&s)
	case "sensor_msgs/msg/Image", "sensor_msgs/msg/CompressedImage":
		s.image = d.camera(kind == "sensor_msgs/msg/CompressedImage")
	case "std_msgs/msg/Float32":
		s.Values = []float64{float64(math.Float32frombits(uint32(d.word())))}
		s.Names = []string{"value"}
	case "std_msgs/msg/Float64":
		s.Values = []float64{d.number()}
		s.Names = []string{"value"}
	case "geometry_msgs/msg/Twist", "geometry_msgs/msg/WrenchStamped", "geometry_msgs/msg/PoseStamped", "sensor_msgs/msg/Imu":
		s.Names = []string{"linear.x", "linear.y", "linear.z", "angular.x", "angular.y", "angular.z"}
		if kind != "geometry_msgs/msg/Twist" {
			d.header()
		}
		switch kind {
		case "geometry_msgs/msg/WrenchStamped":
			s.Names = []string{"force.x", "force.y", "force.z", "torque.x", "torque.y", "torque.z"}
		case "geometry_msgs/msg/PoseStamped":
			s.Names = []string{"x", "y", "z", "qx", "qy", "qz", "qw"}
		case "sensor_msgs/msg/Imu":
			s.Names = []string{"qx", "qy", "qz", "qw", "wx", "wy", "wz", "ax", "ay", "az"}
		}
		for i := range s.Names {
			if kind == "sensor_msgs/msg/Imu" && (i == 4 || i == 7) {
				d.take(72, 8)
			}
			s.Values = append(s.Values, d.number())
		}
		if kind == "sensor_msgs/msg/Imu" {
			d.take(72, 8)
		}
	default:
		s.encoded = encoded
	}
	if d.failed {
		return Sample{}, errSample
	}
	return s, nil
}
