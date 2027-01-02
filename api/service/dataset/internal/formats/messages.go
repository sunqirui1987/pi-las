// 本文件从 ROS 2 容器提取带时间戳的消息，与 ROS 1 共用通道排序和录制时钟。
package formats

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/alicebob/sqlittle"
	"github.com/foxglove/mcap/go/mcap"
	"github.com/sunqirui1987/pi-las/api/service/internal/lerobot"
)

// recording 统计所有分片解压后的消息数和字节，禁止按单文件重置预算。
type recording struct {
	actions map[string]bool
	topics  map[string]*stream
	count   int
	size    int
}

// stream 固定一个话题的消息类型。
type stream struct {
	kind     string
	messages []message
}

// message 保存录制时钟上的纳秒数和独立的 CDR 字节。
type message struct {
	time int64
	body []byte
}

var topicName = regexp.MustCompile("^[A-Za-z0-9_/]{1,96}$")

// add 复制解码器可能在下次迭代中复用的缓冲区。
func (r *recording) add(topic, kind string, stamp int64, body []byte) error {
	if !topicName.MatchString(topic) || kind == "" || len(kind) > 160 || stamp < 0 || len(body) < 4 || len(body) > 16<<20 {
		return invalidFormat("话题、消息类型、时间或消息长度无效")
	}
	if r.topics == nil {
		r.topics = make(map[string]*stream)
	}
	s := r.topics[topic]
	if s == nil {
		s = &stream{kind: kind}
		r.topics[topic] = s
	}
	if s.kind != kind || len(r.topics) > 32 || r.count >= 1000000 || len(body) > MaxInputBytes-r.size {
		return invalidFormat("话题类型不一致或解码后的录制超过限制")
	}
	r.count++
	r.size += len(body)
	s.messages = append(s.messages, message{time: stamp, body: bytes.Clone(body)})
	return nil
}

// channels 按稳定的话题顺序生成列。用每路首末消息的平均采样率对齐，避免依赖文件顺序。
func (r *recording) channels(ctx context.Context, report Report) ([]*lerobot.Channel, error) {
	if report.Messages != nil && int64(r.count) != *report.Messages {
		return nil, invalidFormat("消息总数与 ROS 2 清单不一致")
	}
	if len(report.Topics) > 0 && len(report.Topics) != len(r.topics) {
		return nil, invalidFormat("话题集合与 ROS 2 清单不一致")
	}
	seen := map[string]bool{}
	for _, topic := range report.Topics {
		if seen[topic.Name] || topic.Encoding != "cdr" {
			return nil, invalidFormat("ROS 2 清单中的话题重复或编码不符")
		}
		seen[topic.Name] = true
		s := r.topics[topic.Name]
		if s == nil || s.kind != topic.Type || int64(len(s.messages)) != topic.Samples {
			return nil, invalidFormat("话题或消息数量与 ROS 2 清单不一致")
		}
	}
	for topic := range r.actions {
		stream := r.topics[topic]
		if stream == nil || !lerobot.IsControlMessage(stream.kind) {
			return nil, invalidFormat("指定控制话题缺失或消息类型不支持控制动作")
		}
	}
	keys := map[string]bool{}
	var channels []*lerobot.Channel
	for _, topic := range slices.Sorted(maps.Keys(r.topics)) {
		s := r.topics[topic]
		key := strings.ReplaceAll(strings.TrimPrefix(topic, "/"), "/", "_")
		if keys[key] || key == "" || len(s.messages) < 2 {
			return nil, invalidFormat("话题名称冲突或样本不足，无法确定采样频率")
		}
		keys[key] = true
		slices.SortFunc(s.messages, func(a, b message) int {
			return int(a.time - b.time)
		})
		span := s.messages[len(s.messages)-1].time - s.messages[0].time
		if span <= 0 {
			return nil, invalidFormat("话题缺少有效时间范围")
		}
		c := &lerobot.Channel{Key: key, Action: r.actions[topic], Hz: float64(len(s.messages)-1) * 1e9 / float64(span)}
		for _, msg := range s.messages {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			sample, err := lerobot.Decode(s.kind, base64.StdEncoding.EncodeToString(msg.body))
			if err != nil || c.Add(msg.time, sample) != nil {
				return nil, invalidFormat("消息无法解码、时间重复或通道结构发生变化")
			}
		}
		channels = append(channels, c)
	}
	return channels, nil
}

// mcap 顺序解析有界消息块，不信任文件中的索引偏移。
func (r *recording) mcap(ctx context.Context, body io.Reader) error {
	invalid := invalidFormat("MCAP 必须包含可解码的 ROS 2 CDR 消息")
	lexer, err := mcap.NewLexer(body, &mcap.LexerOptions{
		ValidateChunkCRCs:        true,
		MaxRecordSize:            MaxInputBytes,
		MaxDecompressedChunkSize: MaxInputBytes,
	})
	if err != nil {
		return invalid
	}
	defer lexer.Close()
	schemas := map[uint16]string{}
	channels := map[uint16]*mcap.Channel{}
	before := r.count
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		token, data, err := lexer.Next(nil)
		if errors.Is(err, io.EOF) && r.count > before {
			return nil
		}
		if err != nil {
			return invalid
		}
		switch token {
		case mcap.TokenSchema:
			schema, err := mcap.ParseSchema(data)
			if err != nil {
				return invalid
			}
			schemas[schema.ID] = schema.Name
		case mcap.TokenChannel:
			channel, err := mcap.ParseChannel(data)
			if err != nil || channel.MessageEncoding != "cdr" {
				return invalid
			}
			channels[channel.ID] = channel
		case mcap.TokenMessage:
			msg, err := mcap.ParseMessage(data)
			if err != nil || msg.LogTime > math.MaxInt64 {
				return invalid
			}
			ch := channels[msg.ChannelID]
			if ch == nil {
				return invalid
			}
			if err := r.add(ch.Topic, schemas[ch.SchemaID], int64(msg.LogTime), msg.Data); err != nil {
				return err
			}
		}
	}
}

// db3 只解析录制文件内指定的两张 ROS 2 表，不连接业务库或执行文件中的 SQL。
func (r *recording) db3(ctx context.Context, path string) (err error) {
	invalid := invalidFormat("DB3 缺少标准 ROS 2 话题或 CDR 消息")
	db, err := sqlittle.Open(path)
	if err != nil {
		return invalid
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			err = errors.Join(err, temporaryFailure())
		}
	}()
	topics := map[int64][2]string{}
	var problem error
	err = db.SelectDone("topics", func(row sqlittle.Row) bool {
		var id int64
		var name, kind, encoding string
		if row.Scan(&id, &name, &kind, &encoding) != nil || encoding != "cdr" || len(topics) >= 32 {
			problem = invalid
			return true
		}
		topics[id] = [2]string{name, kind}
		return false
	}, "id", "name", "type", "serialization_format")
	if err != nil || problem != nil {
		return invalid
	}
	before := r.count
	err = db.SelectDone("messages", func(row sqlittle.Row) bool {
		if problem = ctx.Err(); problem != nil {
			return true
		}
		var id, stamp int64
		var body []byte
		if row.Scan(&id, &stamp, &body) != nil {
			problem = invalid
			return true
		}
		topic := topics[id]
		problem = r.add(topic[0], topic[1], stamp, body)
		return problem != nil
	}, "topic_id", "timestamp", "data")
	if problem != nil {
		return problem
	}
	if err != nil || r.count == before {
		return invalid
	}
	return nil
}
