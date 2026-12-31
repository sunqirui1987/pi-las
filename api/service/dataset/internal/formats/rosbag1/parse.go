// Package rosbag1 核验 ROS 1 bag v2 文件头、二进制字段与索引位置。
package rosbag1

import (
	"bytes"
	"encoding/binary"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const signature = "#ROSBAG V2.0\n"

// Metadata 记录写入器在关闭文件时回填的连接数和数据块数。
type Metadata struct {
	Connections uint32
	Chunks      uint32
	Index       uint64
}

// Parse 只接受已封闭且指向文件内索引的非空录制，不扫描整段消息。
func Parse(head []byte, size int64) (Metadata, error) {
	invalid := domain.Problem("INVALID_INPUT", "location", "ROS 1 bag 头部无效或文件未写完索引")
	if len(head) < 21 || !bytes.HasPrefix(head, []byte(signature)) {
		return Metadata{}, invalid
	}
	le := binary.LittleEndian
	n := uint64(le.Uint32(head[len(signature):]))
	if n > uint64(len(head)-21) {
		return Metadata{}, invalid
	}
	var info Metadata
	var header bool
	for data := head[17 : 17+n]; len(data) > 0; {
		if len(data) < 4 {
			return Metadata{}, invalid
		}
		length := uint64(le.Uint32(data))
		if length > uint64(len(data)-4) {
			return Metadata{}, invalid
		}
		name, value, ok := bytes.Cut(data[4:4+length], []byte("="))
		if !ok {
			return Metadata{}, invalid
		}
		switch string(name) {
		case "op":
			header = len(value) == 1 && value[0] == 3
		case "index_pos":
			if len(value) != 8 {
				return Metadata{}, invalid
			}
			info.Index = le.Uint64(value)
		case "conn_count", "chunk_count":
			if len(value) != 4 {
				return Metadata{}, invalid
			}
			if string(name) == "conn_count" {
				info.Connections = le.Uint32(value)
			} else {
				info.Chunks = le.Uint32(value)
			}
		}
		data = data[4+length:]
	}
	first := 21 + n + uint64(le.Uint32(head[17+n:]))
	if !header || size < 1 || info.Index <= first || info.Index >= uint64(size) || info.Connections == 0 || info.Chunks == 0 {
		return Metadata{}, invalid
	}
	return info, nil
}
