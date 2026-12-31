// 本文件按 ROS 1 bag v2 的长度前缀读取连接和消息，限制解压后所有块的总字节数。
package formats

import (
	"bytes"
	"compress/bzip2"
	"context"
	"encoding/binary"
	"io"

	"github.com/pierrec/lz4/v4"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/rosbag1"
)

// bagFields 仅解析当前记录的有界头部。
func bagFields(data []byte) map[string][]byte {
	fields := map[string][]byte{}
	for len(data) >= 4 {
		size := int(binary.LittleEndian.Uint32(data))
		data = data[4:]
		if size > len(data) || len(fields) >= 32 {
			return nil
		}
		key, value, ok := bytes.Cut(data[:size], []byte("="))
		if !ok || len(key) > 64 {
			return nil
		}
		fields[string(key)] = value
		data = data[size:]
	}
	if len(data) != 0 {
		return nil
	}
	return fields
}

// bagRecord 分离记录的头和数据，禁止跨越所在数据块。
func bagRecord(data []byte) (map[string][]byte, []byte, []byte) {
	if len(data) < 8 {
		return nil, nil, nil
	}
	n := int(binary.LittleEndian.Uint32(data))
	if n > len(data)-8 || n > 1<<20 {
		return nil, nil, nil
	}
	size := int(binary.LittleEndian.Uint32(data[4+n:]))
	if size > len(data)-8-n {
		return nil, nil, nil
	}
	fields := bagFields(data[4 : 4+n])
	return fields, data[8+n : 8+n+size], data[8+n+size:]
}

// bag 使用已封闭的索引段读取连接，再依次解码块，不从文件加载动态消息定义。
func (r *recording) bag(ctx context.Context, body []byte) error {
	info, err := rosbag1.Parse(body, int64(len(body)))
	if err != nil {
		return err
	}
	invalid := invalidFormat("ROS 1 bag 的连接、压缩块或消息类型不受支持")
	topics := map[uint32][2]string{}
	index := body[info.Index:]
	for range info.Connections {
		fields, details, rest := bagRecord(index)
		if !bytes.Equal(fields["op"], []byte{7}) || len(fields["conn"]) != 4 || len(topics) >= 32 {
			return invalid
		}
		kind := string(bagFields(details)["type"])
		topics[binary.LittleEndian.Uint32(fields["conn"])] = [2]string{string(fields["topic"]), kind}
		index = rest
	}
	_, _, data := bagRecord(body[len("#ROSBAG V2.0\n"):info.Index])
	remaining := MaxInputBytes
	var chunks uint32
	for len(data) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		fields, chunk, rest := bagRecord(data)
		data = rest
		if bytes.Equal(fields["op"], []byte{4}) {
			continue
		}
		if !bytes.Equal(fields["op"], []byte{5}) || len(fields["size"]) != 4 {
			return invalid
		}
		size := int(binary.LittleEndian.Uint32(fields["size"]))
		if size <= 0 || size > remaining {
			return invalid
		}
		remaining -= size
		var reader io.Reader = bytes.NewReader(chunk)
		switch string(fields["compression"]) {
		case "none":
		case "bz2":
			reader = bzip2.NewReader(reader)
		case "lz4":
			reader = lz4.NewReader(reader)
		default:
			return invalid
		}
		raw, err := io.ReadAll(io.LimitReader(reader, int64(size)+1))
		if err != nil || len(raw) != size {
			return invalid
		}
		chunks++
		for len(raw) > 0 {
			header, payload, next := bagRecord(raw)
			raw = next
			if bytes.Equal(header["op"], []byte{7}) {
				continue
			}
			if !bytes.Equal(header["op"], []byte{2}) || len(header["conn"]) != 4 || len(header["time"]) != 8 {
				return invalid
			}
			topic := topics[binary.LittleEndian.Uint32(header["conn"])]
			stamp := header["time"]
			nanos := binary.LittleEndian.Uint32(stamp[4:])
			if nanos >= 1e9 {
				return invalid
			}
			time := int64(binary.LittleEndian.Uint32(stamp))*1e9 + int64(nanos)
			// 这些定长浮点类型在 ROS 1 与小端 CDR 中具有相同的字段布局。
			var kind string
			var length int
			switch topic[1] {
			case "std_msgs/Float64":
				kind = "std_msgs/msg/Float64"
				length = 8
			case "std_msgs/Float32":
				kind = "std_msgs/msg/Float32"
				length = 4
			case "geometry_msgs/Twist":
				kind = "geometry_msgs/msg/Twist"
				length = 48
			default:
				return invalid
			}
			if len(payload) != length {
				return invalid
			}
			if err := r.add(topic[0], kind, time, append([]byte{0, 1, 0, 0}, payload...)); err != nil {
				return err
			}
		}
	}
	if chunks != info.Chunks {
		return invalid
	}
	return nil
}
