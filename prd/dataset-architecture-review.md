# Dataset 架构与验收

数据集登记管理原件，工作流处理 Episode，交付统一为 LeRobot V3。要将一份云端录制转为训练数据，可以直接连接工作流的输入与输出。选择多份录制时，通过追加节点确定先后次序。具体格式、时间要求和限制见[输入说明](hardware-api.md#转换为-lerobot-v3)。

```mermaid
flowchart LR
    raw["MCAP / DB3 / ROS 1 bag / HDF5"] --> decode["工作流读取通道和时钟"]
    device["设备 API / ROS 2 订阅"] --> seal["封存"]
    decode --> writer["LeRobot V3 写入器"]
    seal --> writer
    writer --> episodes["Episode 索引"]
    cloud["云端 LeRobot V3"] --> episodes
    episodes --> run["直接输出或运行算子"]
    run --> snapshot["共享结果与校对版本"]
    snapshot --> export["导出 LeRobot V3"]
```

## 数据存在哪里

| 阶段       | 保存内容                                                                     | 代码入口                                                                                                                                                               |
| ---------- | ---------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 云端登记   | 原始格式、授权目录、已知设备与时间。浏览原始容器时显示摘要                   | [格式预检](../api/service/dataset/internal/formats/inspect.go)                                                                                                         |
| 设备封存   | 网关保存生成的 LeRobot 文件，个人下载和共享登记分别授权                      | [封存](../api/service/capture/seal.go)、[文件读取](../api/service/capture/archive.go)                                                                                  |
| 工作流读取 | 标准目录直接读。其他容器在请求内转为 LeRobot，临时文件用后删除               | [打开录制](../api/service/dataset/normalized.go)、[转换](../api/service/dataset/internal/formats/convert.go)、[共享写入器](../api/service/internal/lerobot/episode.go) |
| 运行与发布 | 运行私有信息包含输入绑定和取片映射。共享结果仅保留样本索引、来源、修订和标注 | [运行输入与结果快照](../api/service/dataset/workflow_result.go)                                                                                                        |
| 显式导出   | 单来源写一个目录，多来源分别写入独立子目录，最后回读核验并写完成清单         | [导出](../api/service/dataset/export.go)、[读取交付文件](../api/service/dataset/README.md#使用导出文件)                                                                |

## 需要持续守住的边界

- **换绑不改旧结果。** 将 A 与 B 追加为 R，再给 A 换目录。R 和新 A 可以正序或反序追加。结果用 `source_key` 区分三个位置，`dataset_id` 保留登记身份。执行取片仍校验工作台和当前授权。[回归测试](../api/router/workflow_rebind_test.go)
- **不替换原件。** 共享结果依赖原始位置和修订。撤销授权后停止读取。原始对象重新上传后，旧修订不能继续导出。需要脱离原件时先导出完整目录。[路由测试](../api/router/capture_test.go)
- **输入能力有边界。** 能识别文件头不保证能生成训练数据。预检要读取通道、数值、时间轴和必要机位。校验失败应指出对应输入，不创建算子任务。[格式边界测试](../api/service/dataset/internal/formats/convert_test.go)
- **读取成本。** 原始容器的转换结果没有跨请求缓存，预检、复核、取片和导出可能重复解码。反复使用时可将已导出的 LeRobot 目录授予录制读取权限后重新登记。
