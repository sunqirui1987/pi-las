# 数据集服务

这个包把工作台的数据集登记关联到共享录制目录。数据库保留目录引用和必要的索引，采集分片、封存和转换文件通过[托管文件读写](../internal/cloudfile/cloudfile.go)存放在七牛，ROS 2 和设备 API 在[封存](../capture/seal.go)时[生成 LeRobot 文件](../internal/lerobot/episode.go)，工作台通过复合键引用。MCAP、DB3、ROS 1 bag 和 HDF5 在登记事务内创建[转换任务](conversion.go)，由网关独立领取，按[录制修订](../../model/entity/recording.go)复用已完成的标准文件。

大批量目录由[分区服务](../datasetbatch/worker.go)按直接子目录推进，[分区仓储](../../store/dataset_batch.go)负责原子登记、运行受理和进度。每个子目录仍经过本包的录制校验与转换。准备目录和容量测试见[分区与容量边界](../../../docs/engineering/datasets.md#分区与容量边界)。

| 想看什么                              | 从哪里开始                                                                                                                                                                                                                                                                                                                                              |
| ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 采集原件封存后登记                    | [capture.go](capture.go)、[网关接收](../capture/receiver.go)、[协议](../../../prd/hardware-api.md)                                                                                                                                                                                                                                                      |
| 目录分页和格式识别                    | [目录修订](internal/directory/inspection.go)、[格式识别](internal/formats/inspect.go)、[有界读取](internal/formats/containers.go)、[MCAP](internal/formats/mcap/parse.go)、[ROS 1](internal/formats/rosbag1/parse.go)、[ROS 2](internal/formats/rosbag2/parse.go)、[HDF5](internal/formats/hdf5/parse.go)、[SQLite3](internal/formats/sqlite3/parse.go) |
| 校验人工修改与导出清单                | [校对规则](internal/review/validation.go)、[交付](internal/delivery/transfer.go)                                                                                                                                                                                                                                                                        |
| 新建数据集，可选择只登记名称          | [import.go](import.go)                                                                                                                                                                                                                                                                                                                                  |
| 查列表、详情，修改名称或删除          | [registration.go](registration.go)                                                                                                                                                                                                                                                                                                                      |
| 给已有登记绑定目录，或更换原目录      | [binding.go](binding.go)                                                                                                                                                                                                                                                                                                                                |
| 浏览目录、预检并生成目录修订          | [directory.go](directory.go)                                                                                                                                                                                                                                                                                                                            |
| 读取录制索引，生成 Episode 标识和修订 | [recording.go](recording.go)、[LeRobot 解析](internal/formats/lerobot/index.go)                                                                                                                                                                                                                                                                         |
| 浏览 Episode 或播放一个机位           | [preview.go](preview.go)、[preview_video.go](preview_video.go)；七牛直链见 [playback.go](../../storage/kodo/playback.go)，工作流裁剪见 [episode_clip.go](internal/media/episode_clip.go)                                                                                                                                                                                                                         |
| 固定工作流输入或发布结果数据集        | [workflow_result.go](workflow_result.go)、[多来源映射](sources.go)                                                                                                                                                                                                                                                                                      |
| 校对、检查覆盖、更新清单            | [review.go](review.go)                                                                                                                                                                                                                                                                                                                                  |
| 导出到七牛、生成标注列                | [export.go](export.go)、[Parquet 重写](internal/formats/lerobot/export.go)、[写入与回读](../../storage/kodo/results.go)                                                                                                                                                                                                                                 |
| 查看注入的仓储和存储能力              | [service.go](service.go)                                                                                                                                                                                                                                                                                                                                |

登记、绑定和换绑都有三步：先校验请求与目录授权，再查回执；没有回执时，在事务外读取录制并对比预检修订；最后在回执事务内确认授权并写入。绑定只接受已复核的目录，换绑还要求数据库中的目录与编辑时记录的原目录一致。

目录修订覆盖预检时列举的全部对象。标准目录的 Episode 修订覆盖索引引用的对象和统计文件。[打开录制](normalized.go)读取云端标准目录、设备封存文件或已发布的[标准文件](../../store/dataset_file.go)。仅后台任务调用[转换器](internal/formats/convert.go)。转换限制见[支持的录制结构](../../../prd/hardware-api.md#转换为-lerobot-v3)。工作流结果概览按保存的索引与标注分页。多来源概览会逐个核对目录授权和录制修订。取片时使用原始 Episode 编号，再次运行时重新核对全部输入。

## 运行与交付契约

[工作流结果与校对版](result_manifest.go)使用同一种七牛清单。按工作台和内容摘要隔离路径，保存全量标注、主轨、示范顺序与录制修订。数据库只登记清单引用和录制来源。清单读取失败时，禁止从运行回执恢复标注。[七牛对象布局](../../../docs/engineering/datasets.md#云端存储与恢复)将视频与录制索引分开，工作流、人工编辑和训练按修订复用原始媒体，只有显式导出才生成下文的独立目录及 `_SUCCESS.json`。

控制台按工作台共享播放，记录实际操作人。普通录制通过 `GET /internal/datasets/{id}/preview/video` 按机位取得七牛只读地址和时间窗，浏览器按需读取并自动续签。签名允许读取完整分片，播放器按 Episode 定位。托管文件经摘要校验后返回 MP4。

控制台使用同源会话，下列操作均在 `/internal/datasets` 下。校对时要求当前成员能读取原录制和已有结果，并具备有效结果根。原始录制仅允许按当前示范修订创建人工主轨。原始登记和结果版本均可直接导出。

| 方法和相对路径        | 数据与约束                                                                                                                                                                                                                 |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /{id}/preview/depth` | 传 `episode`、`input_revision` 和当前步骤的 `annotation`。按授权读取伪彩 MP4，支持 Range。旧结果首次访问时尝试补存，不接受外部 URL。 |
| `GET /{id}/quality`   | 返回总条数 `total`、含标注条数 `annotated`、动作段数 `actions`、待复核编号 `inspect`。覆盖数不衡量语义准确性。                                                                                                       |
| `POST /{id}/reviews` | 传 `Idempotency-Key` 和 `{"result_revision":"预览返回的摘要","changes":[{"episode":0,"id":"原标注 ID","text":"修正后的完整值"}]}`。原始录制使用空串和示范的 `input_revision`。成功返回同一 `dataset_id`，过期返回 409。另存时用 `name` 替代 `result_revision`。删除传 `"remove":true` 并省略 `text`。上限 1000 项、4 MiB。 |
| `GET /result-targets` | 返回启用的结果存储根列表。                                                                                                                                                                                                 |
| `PUT /{id}/export`    | 请求体 `{"connection_id":"所选结果存储编号"}`。同步回读核验后返回 `bucket`、`prefix`、`files`、`reused`、`bytes`。断线可再次提交同一目标，已确认文件不重写。                                                               |

工作流受理时可填 `parallelism`（1–4，省略按 1，画布初始为 2）。每次最多 1000 条 Episode、4096 个展开步骤、32 MiB 运行计划，总时限 24 小时。同条最多保留 64 个标注，各 64 KiB。工作流裁剪单段上限 120 秒、12 MiB，裁剪或导出源分片上限 128 MiB，Episode 索引单文件上限 32 MiB。超限时在源侧按标准录制目录拆批。续跑在原提交上增加 `resume_run_id` 并使用新的幂等键，服务端复核本人、相同输入修订、工作流版本、执行声明和依赖。结果未知时禁止续跑。

转换中，列表和详情返回 `conversion`，包含 `input_format`、`revision`、`state`、`attempts` 和安全失败信息。失败后带 `Idempotency-Key` 调用 `POST /internal/datasets/{dataset_id}/conversion/retry`，正文为 `{"revision":"当前转换修订"}`。不允许切换输入。运行或读取时不重新转换。

### 使用导出文件

以下是当前导出布局。工作台只更新平台标注列，原帧表中的语言可能与编辑结果不一致。对外使用前请按 [LeRobotDataset v3.0 数据格式](../../../prd/lerobot.md)核对语言列。

单来源结果从 `<结果根>/output/workflow/exports/<dataset_id>/<清单摘要>/` 读取。跨数据集追加后，每个来源分别生成一个 LeRobot 子目录。顶层清单的 `origins` 按输出序号保存原登记编号、来源键和原 Episode。读取第 3 条时，用 `sources[origins[2].source_key]` 定位目录，再读取 `origins[2].episode`。同一登记换绑前后的目录有各自的来源键。目录名的数字只用于区分来源，追加次序以 `origins` 为准。详见[工作流服务](../workflow/README.md)。

先检查 `_SUCCESS.json` 中每一项的 `path`、`size`、`sha256`。用 LeRobot 读取原有数据、视频、任务和帧索引。每帧的 `language_persistent` 保留完整持续指令，`language_events` 保留该帧事件。按[格式示例](../../../prd/lerobot.md)解析当前子任务。标注可从 `meta/annotations.jsonl` 按行读取，也可从 `meta/episodes/` 下 Parquet 的 `pi_las/annotations` 和 `pi_las/action_segments` 两列解码 JSON。起止秒数相对当前 Episode。再次登记时管理员需单独授权录制读取目录。以下命令从已下载的目录运行。

```python
import hashlib
import json
from pathlib import Path

manifest = json.loads(Path("_SUCCESS.json").read_text())
for item in manifest["files"]:
    path = Path(item["path"])
    assert path.stat().st_size == item["size"]
    with path.open("rb") as stream:
        assert hashlib.file_digest(stream, "sha256").hexdigest() == item["sha256"]
directories = manifest["sources"].values() if "sources" in manifest else ["."]
for directory in directories:
    with (Path(directory) / "meta/annotations.jsonl").open() as rows:
        for row in rows:
            sample = json.loads(row)
            print(directory, sample["episode"]["episode_index"], len(sample.get("annotations", [])))
```
