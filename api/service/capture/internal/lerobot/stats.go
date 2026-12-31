// 本文件对实际写入的帧计算归一化统计，跳过不透明字符串，不推测缺失的特征。
package lerobot

import (
	"encoding/json"
	"math"

	"github.com/parquet-go/parquet-go"
)

// moment 用在线方差避免大幅值观测求平方差时的消减误差。
type moment struct {
	count               int64
	low, high, mean, m2 float64
}

// add 按出现次数合并同值样本，相机通道可直接合并强度直方图。
func (m *moment) add(value float64, n int64) {
	if n == 0 {
		return
	}
	if m.count == 0 {
		m.low = value
		m.high = value
	}
	m.low = min(m.low, value)
	m.high = max(m.high, value)
	diff := value - m.mean
	m.count += n
	m.mean += diff * float64(n) / float64(m.count)
	m.m2 += diff * (value - m.mean) * float64(n)
}

// observe 汇总当前帧已量化的轨迹值，维度与写入的列一致。
func (e *episode) observe(columns [][]string, row parquet.Row) {
	row.Range(func(index int, values []parquet.Value) bool {
		key := columns[index][0]
		if e.features[key].Dtype == "string" {
			return true
		}
		axes := e.stats[key]
		if axes == nil {
			axes = make([]moment, len(values))
			e.stats[key] = axes
		}
		for i, value := range values {
			if value.Kind() == parquet.Int64 {
				axes[i].add(float64(value.Int64()), 1)
			} else {
				axes[i].add(float64(value.Float()), 1)
			}
		}
		return true
	})
}

// histogram 统计编码前 RGB 三个通道的真实像素分布。
type histogram [3][256]int64

// observe 每个像素计入对应的颜色通道。
func (h *histogram) observe(rgb []byte) {
	for i, v := range rgb {
		h[i%3][v]++
	}
}

// moments 将像素值归一化到 SDK 图像张量使用的区间。
func (h *histogram) moments() []moment {
	axes := make([]moment, len(h))
	for i, counts := range h {
		for v, count := range counts {
			axes[i].add(float64(v)/255, count)
		}
	}
	return axes
}

// statistics 按 LeRobot 约定输出数值向量和 [通道,1,1] 的图像统计。
type statistics[T any] struct {
	Min   []T    `json:"min"`
	Max   []T    `json:"max"`
	Mean  []T    `json:"mean"`
	Std   []T    `json:"std"`
	Count [1]int `json:"count"`
}

// summary 按指定维度排列各轴的极值、均值和总体标准差。
func summary[T any](axes []moment, frames int, shape func(float64) T) statistics[T] {
	result := statistics[T]{Count: [1]int{frames}}
	for _, axis := range axes {
		result.Min = append(result.Min, shape(axis.low))
		result.Max = append(result.Max, shape(axis.high))
		result.Mean = append(result.Mean, shape(axis.mean))
		result.Std = append(result.Std, shape(math.Sqrt(max(0, axis.m2)/float64(axis.count))))
	}
	return result
}

// statsJSON 将每种特征的形状固定后再序列化，计数指参与统计的帧数。
func (e *episode) statsJSON() ([]byte, error) {
	result := make(map[string]json.RawMessage)
	for key, axes := range e.stats {
		var err error
		if e.features[key].Video != nil {
			result[key], err = json.Marshal(summary(axes, e.frames, func(v float64) [1][1]float64 { return [1][1]float64{{v}} }))
		} else {
			result[key], err = json.Marshal(summary(axes, e.frames, func(v float64) float64 { return v }))
		}
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(result)
}
