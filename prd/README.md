# PI-LAS 系统设计

一条示范从设备进入工作台，经过标注与复核，最终以文件或固定版本交给训练机。下表按用途列出设计与交付协议。

| 文档 | 关注点 |
| --- | --- |
| [产品设计](product-prd.md) | 数据怎样流转，哪些结果可以共享，训练集怎样划分 |
| [LeRobotDataset v3.0 数据格式](lerobot.md) | 从目录和特征定义查到每一帧的任务、子任务、动作、RGB 和深度图 |
| [七牛云上的 LeRobot 数据集](qiniu_lerobot.md) | 原视频放在哪里，工作流和训练如何复用，何时需要独立导出 |
| [交互设计](ued-prd.md) | 在画布上编排，在时间轴上校对，在发布页确认训练输入 |
| [技术架构](technical-prd.md) | 来源修订、任务恢复、结果复用和分片读取如何实现 |

## 按任务查阅

| 任务 | 使用与接入 | 实现细节 |
| --- | --- | --- |
| 接入设备和云目录 | [ROS 2 与设备 API](hardware-api.md) | [转换与分区](../docs/engineering/datasets.md) |
| 构建数据管线 | [多路输入](../docs/workflows/multi-input.md) · [导入与导出](../docs/workflows/transfer.md) | [字段绑定](../docs/engineering/bindings.md) · [执行验证](../docs/engineering/workflow-tests.md) |
| 调用或扩展算子 | [REST API 与 Python SDK](developer.md) | [算子执行](../docs/engineering/operators.md) · [开发工作节点](../api/service/worknode/README.md) |
| 准备训练数据 | [发布与质量报告](../docs/training.md) | [SDK 与训练器接入](../sdk/python/README.md) |

[返回项目首页](../README.md) · [使用指南](../docs/guide.md) · [部署手册](../deploy/README.md) · [运行排障](backend-logging.md)
