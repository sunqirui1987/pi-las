// 本文件定义按操作严格解码的协议与样本校验。ROS 2 以原始 CDR 保存，不解码现场自定义类型。
package capture

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

const maxParts = 4096

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$")

// actionTypes 只允许已知数值布局作为控制指令，不能把图像或不透明消息标为动作。
var actionTypes = []string{
	"sensor_msgs/msg/JointState",
	"geometry_msgs/msg/Twist",
	"geometry_msgs/msg/PoseStamped",
	"geometry_msgs/msg/WrenchStamped",
	"std_msgs/msg/Float32",
	"std_msgs/msg/Float64",
}

var rosType = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_]*/msg/[a-zA-Z][a-zA-Z0-9_]*$")
var rosTopic = regexp.MustCompile("^(/[a-zA-Z_][a-zA-Z0-9_]*)+$")

// Header 指定单次授权内唯一的现场编号，禁止设备指定工作台或操作人。
type Header struct {
	Op        string `json:"op"`
	CaptureID string `json:"capture_id"`
}

// Field 指定数值向量中一项的名称、单位和精度。
type Field struct {
	Name  string `json:"name"`
	Unit  string `json:"unit"`
	Dtype string `json:"dtype"`
}

// Stream 描述按固定语义上报的数值或 ROS 2 原生消息。
type Stream struct {
	Key         string  `json:"key"`
	Kind        string  `json:"kind"`
	Encoding    string  `json:"encoding"`
	Fields      []Field `json:"fields,omitempty"`
	Hz          float64 `json:"hz"`
	Required    bool    `json:"required"`
	Topic       string  `json:"topic,omitempty"`
	MessageType string  `json:"message_type,omitempty"`
}

// Begin 首次写入后固定任务、时间基准和通道。
type Begin struct {
	Device     string     `json:"device,omitempty"`
	RecordedAt *time.Time `json:"recorded_at,omitempty"`
	Header
	Task    string   `json:"task"`
	Clock   string   `json:"clock"`
	Streams []Stream `json:"streams"`
}

// Part 通过 JSONL 封装数值行或保留原字节的 CDR 行。
type Part struct {
	Header
	Key     string `json:"key"`
	Seq     *int   `json:"seq"`
	Start   string `json:"start_ns"`
	End     string `json:"end_ns"`
	Samples int    `json:"samples"`
	SHA256  string `json:"sha256"`
	JSONL   string `json:"jsonl"`
}

// Total 表示现场持久化后确认的通道总量。
type Total struct {
	Key     string `json:"key"`
	Parts   int    `json:"parts"`
	Samples int    `json:"samples"`
}

// Finish 必须列出所有通道，首版不封存已知现场漏采的记录。
type Finish struct {
	Header
	Duration string            `json:"duration_ns"`
	Streams  []Total           `json:"streams"`
	Gaps     []json.RawMessage `json:"gaps"`
}

// Abort 只接受明确的现场取消原因。
type Abort struct {
	Header
	Reason string `json:"reason"`
}

// invalid 只向调用方返回固定校验提示，不回显样本。
func invalid(field, reason string) error {
	return domain.Problem("INVALID_INPUT", field, reason)
}

// valid 校验每种编码独有的字段与长度上限。
func (stream Stream) valid() bool {
	if !stream.Required || !identifier.MatchString(stream.Key) || !identifier.MatchString(stream.Kind) || stream.Hz <= 0 || stream.Hz > 100000 {
		return false
	}
	if stream.Encoding == "cdr" {
		if stream.Kind == "action" && !slices.Contains(actionTypes, stream.MessageType) {
			return false
		}
		return len(stream.Fields) == 0 && len(stream.Topic) <= 255 && rosTopic.MatchString(stream.Topic) && len(stream.MessageType) <= 200 && rosType.MatchString(stream.MessageType)
	}
	if stream.Encoding != "jsonl" || stream.Topic != "" || stream.MessageType != "" || len(stream.Fields) == 0 || len(stream.Fields) > 256 {
		return false
	}
	seen := make(map[string]bool)
	for _, f := range stream.Fields {
		if !identifier.MatchString(f.Name) || seen[f.Name] || !validText(f.Unit, 32) || (f.Dtype != "float32" && f.Dtype != "float64") {
			return false
		}
		seen[f.Name] = true
	}
	return true
}

// validate 拒绝含糊的任务或重复的通道标识。
func (b Begin) validate() error {
	if b.Device != "" && !validText(b.Device, 100) {
		return invalid("device", "请检查采集设备名称")
	}
	if b.RecordedAt != nil && (b.RecordedAt.Year() < 1970 || b.RecordedAt.After(time.Now().Add(5*time.Minute))) {
		return invalid("recorded_at", "请检查录制时间与设备时钟")
	}
	if !validText(b.Task, 512) || !identifier.MatchString(b.Clock) || len(b.Streams) == 0 || len(b.Streams) > 32 {
		return invalid("streams", "请声明任务、时钟和 1 至 32 个通道")
	}
	seen := make(map[string]bool)
	for _, stream := range b.Streams {
		if seen[stream.Key] || !stream.valid() {
			return invalid("streams", "通道标识重复、频率或编码声明无效")
		}
		seen[stream.Key] = true
	}
	return nil
}

// nanoseconds 只接受规范的非负十进制纳秒字符串，非法值返回负数。
func nanoseconds(value string) int64 {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 || strconv.FormatInt(n, 10) != value {
		return -1
	}
	return n
}

// sample 保留空值与零值的区别。
type sample struct {
	Time   string     `json:"t_ns"`
	Values []*float64 `json:"values"`
	CDR    string     `json:"cdr_base64"`
}

// valid 按声明核对消息封装或数值向量，拒绝溢出、空值和混合编码。
func (row sample) valid(stream Stream) bool {
	if stream.Encoding == "cdr" {
		raw, err := base64.StdEncoding.Strict().DecodeString(row.CDR)
		return row.Values == nil && err == nil && len(raw) >= 4 && raw[0] == 0 && raw[1] <= 1
	}
	if row.CDR != "" || len(row.Values) != len(stream.Fields) {
		return false
	}
	for i, v := range row.Values {
		if v == nil || stream.Fields[i].Dtype == "float32" && math.Abs(*v) > math.MaxFloat32 {
			return false
		}
	}
	return true
}

// validateSamples 在持有数据库行锁之前验证分片边界、摘要及样本数量。
func (p Part) validateSamples(stream Stream) (entity.CapturePart, error) {
	start, end := nanoseconds(p.Start), nanoseconds(p.End)
	if p.Seq == nil || *p.Seq < 0 || *p.Seq >= maxParts || start < 0 || end <= start || p.Samples < 1 || p.Samples > 100000 {
		return entity.CapturePart{}, invalid("seq", "请检查分片编号、半开时间区间与样本数")
	}
	if len(p.JSONL) > 8<<20 || !strings.HasSuffix(p.JSONL, "\n") || fmt.Sprintf("%x", sha256.Sum256([]byte(p.JSONL))) != p.SHA256 || strings.Count(p.JSONL, "\n") != p.Samples {
		return entity.CapturePart{}, domain.Problem("INVALID_SAMPLE", "jsonl", "分片大小、换行、摘要或样本总数不符")
	}
	previous := start - 1
	for line := range strings.SplitSeq(strings.TrimSuffix(p.JSONL, "\n"), "\n") {
		var row sample
		decoder := json.NewDecoder(strings.NewReader(line))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&row) != nil || decoder.Decode(new(any)) != io.EOF || !row.valid(stream) {
			return entity.CapturePart{}, domain.Problem("INVALID_SAMPLE", "jsonl", "样本不符合通道声明")
		}
		stamp := nanoseconds(row.Time)
		if stamp <= previous || stamp >= end {
			return entity.CapturePart{}, domain.Problem("INVALID_SAMPLE", "t_ns", "样本必须按时间递增且在片内")
		}
		previous = stamp
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return entity.CapturePart{}, err
	}
	return entity.CapturePart{
		Channel: p.Key, Seq: *p.Seq, StartNS: start, EndNS: end, Samples: p.Samples,
		Payload: payload, Digest: fmt.Sprintf("%x", sha256.Sum256(payload)),
	}, nil
}
