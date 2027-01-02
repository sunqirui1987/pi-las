# Dataset 架构与验收

原始容器在登记后转换一次。工作流、预览和交付都消费 LeRobot V3。设备采集与云端转换共用一套写入器。具体消息类型、时钟和大小限制见[输入要求](../../prd/hardware-api.md#转换为-lerobot-v3)。

```mermaid
flowchart LR
    raw["MCAP / ROS 2 DB3 / ROS 1 bag / HDF5"] --> recording["录制与目录修订"]
    recording --> job["后台转换任务"]
    job --> files["七牛云 LeRobot 文件"]
    files --> dataset["就绪的 LeRobot V3 数据集"]
    device["设备 API / ROS 2"] --> seal["封存"]
    seal --> dataset
    cloud["云端 LeRobot V3"] --> dataset
    dataset --> preview["Episode 预览"]
    dataset --> workflow["工作流运行"]
    workflow --> versions["结果及校对版本"]
    versions --> export["LeRobot V3 交付"]
```

## 分区与容量边界

在「数据集 → 分区作业」选择父目录。例如 `input/raw/imports/day1/` 下有 `arm01/one.mcap` 和 `arm02/meta/info.json`，后者连同其完整 LeRobot 文件组成第二份录制。每个直接子目录是独立分区。父目录下的散文件不会自动归组，混合多份录制或含多层录制根的子目录需要先整理。扫描期间保持对象和目录稳定，七牛逐页列举不提供整个父目录的同一时刻快照。

- [批次](../../api/model/entity/dataset_batch.go)保留工作台、发起人、源目录、可选工作流修订、导出位置和累计统计。[分区](../../api/model/entity/dataset_partition.go)保存子目录、输入修订、阶段、租约、原运行与结果 ID。目录第 0 项保存扫描游标和扫描错误，独立于录制失败计数。每页最多发现 100 个直接子目录。未结算分区达到 100 个时暂停发现新目录，允许正在处理的一页完成。单个批次不要求所有清单同时驻留内存。
- 每份录制最多 5,000 个对象，原始容器合计最多 128 MiB，预检时即核对总量。MCAP 顺序解码，DB3 与 HDF5 边下载边写私有临时文件，ROS 1 bag 仍需在内存中随机读取。解码消息与生成的标准文件占用内存，转换按网关串行执行。单个视频分片上限 128 MiB。原生 LeRobot 每份最多 20,000 个 Episode，运行工作流时每份最多 1,000 个，另受运行计划和算子预算限制。
- 工作流只用主输入，受理前核对分区固定的登记、目录和原件修订。相同人员的同一工作流有运行在途时，后续分区等待。修改工作流后尚未受理的分区会报告修订冲突。已受理的运行只查原编号，终态失败不自动重发。导出中断后重试原分区，复核已写对象，按独立结果目录生成完成清单。
- 输入字节数只统计已成功登记的源目录对象长度，包含辅助文件，不能作为实际传输量、云端占用或费用的依据。100 TB 可按多份录制组织，吞吐取决于对象数、网络、限流、转换和工作流时长。没有对单目录、单文件或单次运行取消限制。

## 持久化边界

| 对象                                                     | 责任与约束                                                                                                                                                              |
| -------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [Recording](../../api/model/entity/recording.go)            | 保存需要转换的源目录、原始格式和完整清单修订。修订覆盖位置和对象版本。同一工作台登记相同修订时复用。                                                                    |
| [ConversionTask](../../api/model/entity/conversion_task.go) | 记录操作人、状态、尝试次数、租约和失败原因。多个登记可以等待同一次转换。                                                                                                |
| [DatasetFile](../../api/model/entity/dataset_file.go)       | 每个生成文件记录连接、空间、前缀、对象键、长度和摘要。正文保存在七牛。转换成功之前没有部分产物可见。                                                                    |
| [Dataset](../../api/model/entity/dataset.go)                | 登记入口保留名称和来源。直接引用已校验的云端目录、设备封存或已转换的产物。尚未就绪的登记只能查看原件摘要。                                                              |
| [DatasetVersion](../../api/model/entity/dataset_version.go) | 每次工作流发布或校对另存形成独立登记，快照保留原始 Episode、修订和标注。多来源另有[版本来源表](../../api/model/entity/dataset_version_source.go)，私有运行信息留在工作流。 |

## 转换、恢复和复用

1. 登记、首次绑定或换绑时复核目录。原始容器的目录引用与待转换任务一起入库。直接输入 LeRobot 时读取索引和实际帧，拒绝损坏文件。
2. [网关后台循环](../../api/service/dataset/conversion.go)按工作台领取任务，QUEUED 进入 RUNNING。每个网关串行处理，每次转换限时五分钟，租约六分钟。进程退出后由下一次领取接管过期任务。
3. [转换器](../../api/service/dataset/internal/formats/convert.go)在事务外核对清单、通道和共同时间范围。[校验器](../../api/service/dataset/internal/formats/lerobot/frames.go)读取实际帧，核对全局与局部序号、时间戳、任务编号和向量。提交前再查操作人、目录和租约。
4. [仓储](../../api/store/conversion.go)在七牛上传、回读并校验全部文件后，将索引与 READY 状态一起提交。转换失败进入 FAILED，成员可在详情重试。原件修订变化需要重新登记。数据库提交失败时事务整体回滚，过期后重领。
5. 读取时复核原目录授权。已转换文件与源目录后续修改相互独立，读取不会触发重算。直接引用云端 LeRobot 的结果仍依赖源文件及统计修订。回收派生文件索引前检查所有登记和版本引用。删除登记不会删除云端对象。

## 云端存储与恢复

在「存储管理」启用一个七牛结果目录，授予该目录读取和写入权限。没有可用目录或存在多个启用目录时，自动写入会停止。已发布文件按原连接和路径读取。停用连接或更换目录会阻止后续读取。

[对象路径](../../api/storage/layout.go)相对于已授权的公共根，例如 `pilas/`。同一空间可单独授权 `pilas/input/raw/imports/` 作为外部录制来源。不要把托管根整体公开为录制源。

| 七牛相对键 | 内容与复用规则 |
| --- | --- |
| `input/raw/<工作台摘要>/<视频摘要>.mp4` | 封存和转换共用，按 MP4 原始字节计算 SHA-256。压缩参数不同可能产生不同对象 |
| `input/record/captures/<录制编号>/parts/<摘要>.json` | 接收的原始报文，按录制隔离，重试不覆盖 |
| `input/record/captures/<录制编号>/<修订>/lerobot/` | 封存的元数据、帧表、文件映射 |
| `input/record/converted/<录制修订>/` | MCAP、DB3、bag、HDF5 转换结果，原容器保留在来源 |
| `output/workflow/<工作台摘要>/<内容摘要>/manifest.json` | 工作流和人工编辑共用的不可变标注与示范清单 |
| `output/train/<工作台摘要>/<内容摘要>/manifest.json` | 发布参数和固定来源。发布编号、创建时间、Key 关联独立管理，相同内容可再次授权 |
| `output/workflow/exports/<数据集编号>/<修订>/` | 显式要求完整交付时写入独立文件，最后写 `_SUCCESS.json` |

[录制文件映射](../../api/service/internal/cloudfile/recording.go)在全部文件核验后写入 `objects.json`。其键是官方相对路径，值为托管根内的 `key`、`bytes` 和 `sha256`。例如 `videos/observation.images.front/chunk-000/file-000.mp4` 可指向共享区的一份视频。数据库按录制和逻辑路径登记引用，所有消费者均先核验当前授权。设备只能访问其录制，封存流程额外允许按所写字节核对共享键，设备无权按摘要读取共享视频。

发布事务不等待七牛。先落盘并回读，再锁定授权和来源修订提交。清单写入失败不产生可用版本。人工编辑使用同一数据集编号，历史版本保留原对象引用。禁止按目录名寻找旧版或批量清理共享文件，恢复时数据库、网关密钥、托管根及外部来源缺一不可。

- [读写服务](../../api/service/internal/cloudfile/cloudfile.go)逐对象核验长度和 SHA-256。写入中断后，同内容对象可复用，遇到不同内容会停止。未提交的对象不对工作台发布，可能继续占用云端空间。请勿对仍被引用的目录设置过期删除。
- PostgreSQL 中三张文件表只保存索引。旧表为空时由显式迁移移除正文列。若仍有文件，迁移拒绝执行，避免数据丢失。

## 验收入口

- [分区与恢复](../../api/router/dataset_batch_test.go)验证不同成员回执隔离、重启接管、失败筛选、转换及交付重试。测试使用真实 PostgreSQL 与模拟录制源。
- [容量验收](../../api/router/dataset_capacity_test.go)在配置本机测试库后运行 `go test -tags capacitytest -count=1 -timeout 20m -run '^TestDatasetCapacity$' ./api/router`。临时 schema 写入 100 万条登记和 100 万条分区引用，每份模拟 100 MB，校验目录首尾页、分区尾页和 100 TB 汇总。该测试没有读取、转换或交付 100 TB 正文。
- [转换与导出](../../api/router/capture_test.go)覆盖四种输入、缺少帧率、重试回执、重建服务、预览、导出与重新登记。
- [租约与轨迹](../../api/router/conversion_test.go)覆盖并发领取、过期接管、失败回滚、跨工作台隔离、共享产物引用、截断分片与统计变更。
- [换绑与追加](../../api/router/workflow_rebind_test.go)验证同一登记的不同绑定可分别追溯。多来源交付按 [完成清单](../../api/service/dataset/README.md#使用导出文件) 中的来源键定位。
- [云端验收](../../api/router/cloud_storage_test.go)通过 `go test -tags cloudtest -count=1 -run '^TestCloudStorage$' ./api/router -args -cloud-config /absolute/path/to/cloud.yaml` 显式运行。设置本地 PostgreSQL 的 `PILAS_TEST_DATABASE_URL`，按[样例](../../configs/acceptance.example.yaml)在仓库外准备私有配置，指定独立的七牛测试结果目录。使用临时 schema，向随机子目录上传合成测力分片、封存文件和测试 MCAP 的转换产物，再将本次生成的 LeRobot 目录作为隔离录制源，通过批次路由在真实七牛列举和重新登记。完成后云端样本保留。
