// Package mcap 读取文件头、尾部定位记录与有界统计摘要，不解压消息块。
package mcap

import (
	"bytes"
	"encoding/binary"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const magic = "\x89MCAP0\r\n"
const footerSize = 37

// Metadata 的时间是统计记录中的首末消息接收时刻，缺少可用摘要时只返回头部信息。
type Metadata struct {
	Profile  string
	Library  string
	Messages uint64
	Channels uint32
	StartNS  uint64
	EndNS    uint64
}

// field 读取带四字节长度前缀的 UTF-8 字符串，禁止越界声明。
func field(data []byte) (string, []byte, bool) {
	if len(data) < 4 {
		return "", nil, false
	}
	n := uint64(binary.LittleEndian.Uint32(data))
	if n > uint64(len(data)-4) || !utf8.Valid(data[4:4+n]) {
		return "", nil, false
	}
	return string(data[4 : 4+n]), data[4+n:], true
}

// Parse 校验首尾标志、记录边界和偏移，仅在整个摘要包含于尾部窗口时读取统计。
func Parse(head, tail []byte, size int64) (Metadata, error) {
	invalid := domain.Problem("INVALID_INPUT", "location", "MCAP 首尾记录或统计摘要无效")
	if len(head) < 25 || len(tail) < footerSize || !bytes.HasPrefix(head, []byte(magic)) || head[8] != 1 || !bytes.HasSuffix(tail, []byte(magic)) {
		return Metadata{}, invalid
	}
	le := binary.LittleEndian
	length := le.Uint64(head[9:])
	if length > uint64(len(head)-17) || size < 17+int64(length)+13+footerSize {
		return Metadata{}, invalid
	}
	profile, rest, ok := field(head[17 : 17+length])
	if !ok {
		return Metadata{}, invalid
	}
	library, rest, ok := field(rest)
	if !ok || len(rest) != 0 {
		return Metadata{}, invalid
	}
	meta := Metadata{Profile: profile, Library: library}
	footer := tail[len(tail)-footerSize:]
	if footer[0] != 2 || le.Uint64(footer[1:]) != 20 {
		return Metadata{}, invalid
	}
	start, stop := le.Uint64(footer[9:]), le.Uint64(footer[17:])
	limit := uint64(size - footerSize)
	if start == 0 && stop == 0 {
		return meta, nil
	}
	if stop == 0 {
		stop = limit
	}
	if start < 17+length+13 || start >= stop || stop > limit || size < int64(len(tail)) {
		return Metadata{}, invalid
	}
	base := uint64(size - int64(len(tail)))
	if start < base {
		return meta, nil
	}
	for data := tail[start-base : stop-base]; len(data) > 0; {
		if len(data) < 9 {
			return Metadata{}, invalid
		}
		n := le.Uint64(data[1:])
		if n > uint64(len(data)-9) {
			return Metadata{}, invalid
		}
		if data[0] == 0x0b {
			if n < 46 {
				return Metadata{}, invalid
			}
			stats := data[9 : 9+n]
			meta.Messages = le.Uint64(stats)
			meta.Channels = le.Uint32(stats[10:])
			meta.StartNS = le.Uint64(stats[26:])
			meta.EndNS = le.Uint64(stats[34:])
			if meta.EndNS < meta.StartNS || uint64(le.Uint32(stats[42:])) > n-46 {
				return Metadata{}, invalid
			}
		}
		data = data[9+n:]
	}
	return meta, nil
}
