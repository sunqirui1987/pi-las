package managedagents

// 本文件定义工具循环使用的事件子集；未知事件由本地服务忽略。
import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
)

var identifier = regexp.MustCompile("^[A-Za-z0-9_-]{1,160}$")

// Content 是事件中允许消费或发送的文本部分。
type Content struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// StopReason 标记一轮完成或等待指定工具结果。
type StopReason struct {
	Type string   `json:"type"`
	IDs  []string `json:"event_ids"`
}

// Event 只映射当前支持的七牛字段，不保留调试或推理数据。
type Event struct {
	ID       string          `json:"id,omitempty"`
	Sequence int64           `json:"sequence_number,omitempty"`
	Type     string          `json:"type"`
	Name     string          `json:"name,omitempty"`
	Input    json.RawMessage `json:"input,omitempty"`
	ToolID   string          `json:"custom_tool_use_id,omitempty"`
	Content  []Content       `json:"content,omitempty"`
	Reason   *StopReason     `json:"stop_reason,omitempty"`
	IsError  bool            `json:"is_error,omitempty"`
}

// Stream 消费有界 SSE 帧，不把上游原文传到浏览器。
type Stream struct {
	body    io.ReadCloser
	scanner *bufio.Scanner
}

// newStream 限制单行和合并后的帧大小。
func newStream(body io.ReadCloser) *Stream {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), 256<<10)
	return &Stream{body: body, scanner: scanner}
}

// Close 结束上游订阅并释放连接。
func (s *Stream) Close() error {
	return s.body.Close()
}

// Next 读下一条完整 SSE 数据，保留多行 JSON 并跳过心跳。
func (s *Stream) Next() (Event, error) {
	var payload strings.Builder
	for s.scanner.Scan() {
		line := s.scanner.Text()
		if line == "" && payload.Len() > 0 {
			var event Event
			if err := json.Unmarshal([]byte(payload.String()), &event); err != nil {
				return Event{}, errors.New("七牛事件格式异常")
			}
			return event, nil
		}
		if value, ok := strings.CutPrefix(line, "data:"); ok {
			if payload.Len()+len(value)+1 > 256<<10 {
				return Event{}, errors.New("七牛事件超过大小限制")
			}
			payload.WriteString(strings.TrimPrefix(value, " "))
			payload.WriteByte(10)
		}
	}
	if s.scanner.Err() != nil {
		return Event{}, errors.New("七牛事件连接中断")
	}
	return Event{}, io.EOF
}
