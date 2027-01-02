# LeRobot V3 基准测试 · Benchmark

[首页](../README.md) · [Home](../README.en.md) · [BenchmarkBuildEpisode](../api/service/internal/lerobot/benchmark_test.go) · [Build](../api/service/internal/lerobot/episode.go)

每次调用 `Build` 在内存中生成一条 Episode。输入为两路 30 Hz 的模拟数据，分别记录六轴关节状态和六轴控制指令。计时包括时间对齐、统计计算、Parquet 和 JSON 生成，不含样本准备、视频编码、磁盘或网络传输。

Each call to `Build` creates one episode in memory from two synthetic 30 Hz streams of six-axis joint states and commands. Timing covers alignment, statistics, and Parquet and JSON generation. It excludes input preparation, video encoding, disk I/O, and network transfers.

## 测试结果 · Results

Apple M1 Pro · macOS arm64 · Go 1.25.6 · [`ee7ee50`](https://github.com/sunqirui1987/pi-las/commit/ee7ee505850b) · 5 次运行的中位数 / median of 5 runs

| 帧数 Frames | 耗时 Time/op | 分配字节 B/op | 分配次数 Allocs/op |
| ---: | ---: | ---: | ---: |
| 300 | 1.18 ms | 6,928,902 | 1,189 |
| 3,000 | 4.55 ms | 7,548,652 | 1,183 |

## 本地复跑 · Run from the repository root

```sh
go test ./api/service/internal/lerobot -run '^$' -bench '^BenchmarkBuildEpisode$' -benchmem -count=5
```
