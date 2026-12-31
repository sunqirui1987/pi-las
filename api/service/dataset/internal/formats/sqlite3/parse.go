// Package sqlite3 校验 SQLite3 数据库页与模式表根页，无需连接数据库或执行文件中的 SQL。
package sqlite3

import (
	"bytes"
	"encoding/binary"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// Metadata 显示数据库实际页数、字节数和模式版本，不能代替 ROS 2 消息统计。
type Metadata struct {
	PageSize int64
	Pages    int64
	Schema   uint32
}

// Parse 核对库头、页长和文件边界，拒绝不具备有效模式页的残缺容器。
func Parse(data []byte, size int64) (Metadata, error) {
	invalid := domain.Problem("INVALID_INPUT", "location", "SQLite3 数据库页或模式表无效")
	if len(data) < 108 || !bytes.HasPrefix(data, []byte("SQLite format 3\x00")) {
		return Metadata{}, invalid
	}
	be := binary.BigEndian
	page := int64(be.Uint16(data[16:]))
	if page == 1 {
		page = 65536
	}
	if page < 512 || page > 65536 || page&(page-1) != 0 || size < page || size%page != 0 || page-int64(data[20]) < 480 {
		return Metadata{}, invalid
	}
	if data[18] < 1 || data[18] > 2 || data[19] < 1 || data[19] > 2 || !bytes.Equal(data[21:24], []byte{64, 32, 32}) {
		return Metadata{}, invalid
	}
	count := int64(be.Uint32(data[28:]))
	if count != 0 && be.Uint32(data[24:]) == be.Uint32(data[92:]) && count != size/page {
		return Metadata{}, invalid
	}
	schema := be.Uint32(data[44:])
	if schema < 1 || schema > 4 || (data[100] != 5 && data[100] != 13) || be.Uint16(data[103:]) == 0 {
		return Metadata{}, invalid
	}
	return Metadata{PageSize: page, Pages: size / page, Schema: schema}, nil
}
