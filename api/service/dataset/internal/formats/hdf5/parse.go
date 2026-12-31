// Package hdf5 识别 HDF5 超级块和根组位置，不假定任意容器都包含机器人动作。
package hdf5

import (
	"bytes"
	"encoding/binary"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// Metadata 描述超级块版本与根组对象地址。
type Metadata struct {
	Version    byte
	OffsetSize byte
	Root       uint64
}

// offset 仅处理常用的四字节与八字节小端文件地址。
func offset(data []byte, width int) uint64 {
	if width == 4 {
		return uint64(binary.LittleEndian.Uint32(data))
	}
	return binary.LittleEndian.Uint64(data)
}

// Parse 在头部窗口内按合法的用户前导区长度查找超级块，检查文件末尾与根对象地址。
func Parse(head []byte, size int64) (Metadata, error) {
	invalid := domain.Problem("INVALID_INPUT", "location", "HDF5 超级块、文件长度或根组地址无效")
	for pos := 0; pos+96 <= len(head); pos = max(512, pos*2) {
		data := head[pos:]
		if !bytes.HasPrefix(data, []byte("\x89HDF\r\n\x1a\n")) {
			continue
		}
		version := data[8]
		width, first, rootIndex := int(data[9]), 12, 3
		switch version {
		case 0, 1:
			width, first, rootIndex = int(data[13]), 24, 5
			if version == 1 {
				first += 4
			}
		case 2, 3:
		default:
			return Metadata{}, invalid
		}
		if width != 4 && width != 8 {
			return Metadata{}, invalid
		}
		base := offset(data[first:], width)
		end := offset(data[first+2*width:], width)
		root := offset(data[first+rootIndex*width:], width)
		if size < 1 || base != uint64(pos) || end > uint64(size) || end <= base || root < uint64(first+(rootIndex+1)*width) || root >= end-base {
			return Metadata{}, invalid
		}
		return Metadata{Version: version, OffsetSize: byte(width), Root: root}, nil
	}
	return Metadata{}, invalid
}
