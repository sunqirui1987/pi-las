// 本文件在受限行范围内读取 Parquet，不依赖分片内只有一个 Episode 的假设。
package dataset

import (
	"bytes"
	"context"
	"io"
	"math"

	"github.com/parquet-go/parquet-go"
)

// parquetColumns 将顶层字段映射到唯一叶列，支持 Arrow 的向量 LIST。
type parquetColumns map[string]int

// visitParquet 限制读取范围；exact 为真时读取精确行数，否则读取剩余全文件且检查上限。
func visitParquet(ctx context.Context, body []byte, offset, limit int64, exact bool, visit func(parquetColumns, parquet.Row) error) error {
	file, err := parquet.OpenFile(bytes.NewReader(body), int64(len(body)), parquet.SkipPageIndex(true), parquet.SkipBloomFilters(true))
	if err != nil || offset < 0 || limit < 0 || offset > file.NumRows() {
		return invalidDataset("Parquet 文件或行范围无效")
	}
	count := file.NumRows() - offset
	if (!exact && count > limit) || (exact && count < limit) {
		return invalidDataset("Parquet 行数与索引不一致")
	}
	if exact {
		count = limit
	}
	columns := make(parquetColumns)
	for i, path := range file.Schema().Columns() {
		if _, exists := columns[path[0]]; exists {
			columns[path[0]] = -1
			continue
		}
		columns[path[0]] = i
	}
	if len(columns) > 2048 {
		return invalidDataset("Parquet 列数超过平台限制")
	}
	for _, group := range file.RowGroups() {
		if count == 0 {
			break
		}
		if offset >= group.NumRows() {
			offset -= group.NumRows()
			continue
		}
		length := min(count, group.NumRows()-offset)
		if err := visitGroup(ctx, group, offset, length, columns, visit); err != nil {
			return err
		}
		offset = 0
		count -= length
	}
	if count != 0 {
		return invalidDataset("Parquet 行组未覆盖索引范围")
	}
	return nil
}

// visitGroup 逐行检查取消，每次只交付当前 Episode 对应的行。
func visitGroup(ctx context.Context, group parquet.RowGroup, offset, length int64, columns parquetColumns, visit func(parquetColumns, parquet.Row) error) error {
	rows := group.Rows()
	defer rows.Close()
	if err := rows.SeekToRow(offset); err != nil {
		return invalidDataset("无法定位 Parquet 行组")
	}
	buffer := make([]parquet.Row, 1)
	for i := int64(0); i < length; i++ {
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

// finite 排除不能做轨迹检查或写入 JSON 的数值。
func finite(number float64) bool {
	return !math.IsNaN(number) && !math.IsInf(number, 0)
}
