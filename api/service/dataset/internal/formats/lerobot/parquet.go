// 本文件有界读取 LeRobot 的索引、帧表与评分分片。
package lerobot

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"

	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/encoding/thrift"
	"github.com/parquet-go/parquet-go/format"
)

// parquetColumns 将顶层字段映射到唯一叶列，支持 Arrow 的向量 LIST。
type parquetColumns map[string]int

// openTable 仅在内存中去掉全空列的 UNKNOWN 注解，保留页、物理类型和空值层级。
// Arrow 可将未使用的 camera、tool_calls 推断为 Null，parquet-go 无法为 Null 创建字典。
func openTable(body []byte) (*parquet.File, error) {
	invalid := invalidDataset("Parquet 文件尾无效")
	if len(body) < 12 || string(body[len(body)-4:]) != "PAR1" {
		return nil, invalid
	}
	end := len(body) - 8
	size := int(binary.LittleEndian.Uint32(body[end:]))
	if size <= 0 || size > end-4 || size > maxIndexBytes {
		return nil, invalid
	}
	var meta format.FileMetaData
	protocol := new(thrift.CompactProtocol)
	if err := thrift.Unmarshal(protocol, body[end-size:end], &meta); err != nil {
		return nil, invalid
	}
	changed := false
	for i := range meta.Schema {
		field := &meta.Schema[i]
		if field.LogicalType != nil && field.LogicalType.Unknown != nil {
			field.LogicalType = nil
			changed = true
		}
	}
	if changed {
		footer, err := thrift.Marshal(protocol, &meta)
		if err != nil {
			return nil, invalid
		}
		body = append(body[:end-size:end-size], footer...)
		body = binary.LittleEndian.AppendUint32(body, uint32(len(footer)))
		body = append(body, "PAR1"...)
	}
	return parquet.OpenFile(bytes.NewReader(body), int64(len(body)), parquet.SkipPageIndex(true), parquet.SkipBloomFilters(true))
}

// visitParquet 检查索引行数上限，逐行交付各行组的数据。
func visitParquet(ctx context.Context, body []byte, limit int64, visit func(parquetColumns, parquet.Row) error) error {
	file, err := openTable(body)
	if err != nil || limit < 0 || file.NumRows() > limit {
		return invalidDataset("Parquet 文件无效或行数超过索引范围")
	}
	columns, err := tableColumns(file)
	if err != nil {
		return err
	}
	for _, group := range file.RowGroups() {
		if err := visitGroup(ctx, group, columns, visit); err != nil {
			return err
		}
	}
	return nil
}

// tableColumns 将帧窗口与整表校验映射到相同的语言叶列。
func tableColumns(file *parquet.File) (parquetColumns, error) {
	columns := make(parquetColumns)
	for i, path := range file.Schema().Columns() {
		if (path[0] == persistentKey || path[0] == eventsKey) && len(path) >= 4 {
			columns[path[0]+"/"+path[3]] = i
		}
		if _, exists := columns[path[0]]; exists {
			columns[path[0]] = -1
			continue
		}
		columns[path[0]] = i
	}
	if len(columns) > 2048 {
		return nil, invalidDataset("Parquet 列数超过平台限制")
	}
	return columns, nil
}

// visitGroup 逐行检查取消，每次只交付当前索引行。
func visitGroup(ctx context.Context, group parquet.RowGroup, columns parquetColumns, visit func(parquetColumns, parquet.Row) error) error {
	rows := group.Rows()
	defer rows.Close()
	buffer := make([]parquet.Row, 1)
	for i := int64(0); i < group.NumRows(); i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := rows.ReadRows(buffer)
		if n != 1 || (err != nil && err != io.EOF) {
			return invalidDataset("无法读取 Parquet 行")
		}
		if err := visit(columns, buffer[0]); err != nil {
			return err
		}
	}
	return nil
}

// values 返回当前行的字段值，缺失和不支持的多叶结构不默认为零。
func (c parquetColumns) values(row parquet.Row, field string) []parquet.Value {
	index, ok := c[field]
	if !ok || index < 0 {
		return nil
	}
	var result []parquet.Value
	row.Range(func(column int, values []parquet.Value) bool {
		if column == index {
			result = values
		}
		return column < index
	})
	return result
}

// integer 读取标量索引，缺失、空值或错误类型返回负一。
func (c parquetColumns) integer(row parquet.Row, field string) int64 {
	values := c.values(row, field)
	if len(values) != 1 {
		return -1
	}
	switch values[0].Kind() {
	case parquet.Int32:
		return int64(values[0].Int32())
	case parquet.Int64:
		return values[0].Int64()
	default:
		return -1
	}
}

// number 读取浮点标量，缺失或错误物理类型返回 NaN。
func (c parquetColumns) number(row parquet.Row, field string) float64 {
	values := c.values(row, field)
	if len(values) != 1 {
		return math.NaN()
	}
	return asNumber(values[0])
}

// asNumber 读取支持的 Parquet 浮点值，不转换字符串或缺失值。
func asNumber(value parquet.Value) float64 {
	switch value.Kind() {
	case parquet.Float:
		return float64(value.Float())
	case parquet.Double:
		return value.Double()
	default:
		return math.NaN()
	}
}

// finite 拒绝不能用于相机时间范围的浮点值。
func finite(number float64) bool {
	return !math.IsNaN(number) && !math.IsInf(number, 0)
}
