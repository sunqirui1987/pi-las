# 采集 API 与 ROS 2

[开发者接入](developer.md) · [ROS 2 订阅](#网关接收-ros-2) · [设备上传与回执](#设备通过-http-上传) · [分片重试](#分片校验与重试)

所有登录成员可从工作台左侧栏进入「数据采集」，也可从「新建数据集 → 设备采集」进入同一页面。「我的 ROS 2 采集」与「我的 API 采集」分别列出本人订阅与上传记录，两页均有开发文档。采集完成后选择「登记数据集」建立共享引用。设备采集和云端导入统一提供 LeRobot V3。云端原始容器登记后由后台转换，原件保持不变。视频节点仍需真实机位。

设备采集和云端容器转换需要管理员在「存储管理」启用一个具备读写权限的七牛结果目录。分片、封存和转换文件都保存在该目录。停用或更换连接前请核对已有录制引用。[目录结构与恢复说明](../docs/engineering/datasets.md#云端存储与恢复)

## 网关接收 ROS 2

1. 在「ROS 2」点击「启动 ROS 2 接收器」，分别填写录制名称、任务指令、设备和秒数。任务指令最多 512 字。每路填写唯一通道名，限 1 至 80 个字母、数字、下划线或短横线。相机可按实际机位命名，如 front、wrist。订阅顺序不决定机位。弹窗显示网关实际使用的 `ROS_DOMAIN_ID`。选择 1 至 8 个不同的绝对话题、标准消息类型及标称频率。填写实际发布频率，供封存时对齐。
2. 点击「启动接收」。网关领取计划并启动独立的只读进程。订阅建立后显示「等待消息」，收到首个分片后显示「接收中」。发布端只需运行自己的 ROS 2 节点，不需要平台凭证。
3. 到达指定时长或点击「停止接收并封存」后，网关核验每路分片。任一路没有收到消息就不会封存。网关按序上传，停止后会等待已接收的分片写入。待处理事件超过接收缓冲上限时，录制失败并返回 RECEIVER_BACKLOG，请检查存储速度或降低图像码率后重新录制。订阅采用传感器 QoS，可能因网络或处理速度丢帧，封存只说明已收到的数据自洽。含动作时每个话题只用一个发布器。中间件提供发布序号时，接收器在首条消息后检查连续性，跳号、重复或倒退报 MESSAGE_GAP。无法据此发现首尾漏收或没有序号的消息缺失，重要录制请对照发布端计数。
4. 封存后下载 LeRobot ZIP 或登记。仅观测时使用网关单调时钟。含动作时各路统一使用 DDS 发布时间，设备与网关须同步系统时钟。时间倒退、早于录制起点或晚于回调时刻会报 SOURCE_CLOCK。设备内部的观测延迟应结合控制器日志核对。

### 在本机运行发射器

已有设备时，在现场 ROS 2 环境用 `ros2 topic list -t` 核对话题和类型，按实际话题填写接收器，移除未使用的默认通道。网关不运行发射器。

联调可保留默认两路订阅。在页面点击「下载本地发射器」，进入保存 [ros_publisher.py](../frontend/public/samples/ros_publisher.py) 的目录，按页面显示的域编号选择以下一种方式运行。

**Docker** 适合本机没有 ROS 2 或提示 `No module named 'rclpy'` 的情况。启动 Docker，使用支持 host 网络的环境。此命令从当前目录读取脚本，在容器内使用 ROS 2 依赖。

```bash
docker run --rm --init -i --network host -e ROS_DOMAIN_ID=0 -e FASTDDS_BUILTIN_TRANSPORTS=UDPv4 ros:jazzy-ros-core python3 -u - < ros_publisher.py
```

如果你有 PI-LAS 源码，也可以在 **pi-las 仓库根目录** 执行 `ROS_DOMAIN_ID=0 make ros-publisher`。其他目录缺少对应的 Makefile 目标时，使用上面的 Docker 命令即可。

**原生 Python** 仅用于已经加载 ROS 2 且当前解释器可以导入 rclpy 和 sensor_msgs 的终端。

```bash
ROS_DOMAIN_ID=0 python3 ros_publisher.py
```

本地服务持续以 20 Hz 发布同时间戳的 `/pilas_sim/joint_states`（JointState）与 `/pilas_sim/front`（Image），只发送示例关节反馈和灰度图像。可在接收器之前或之后启动。停止接收只结束本次录制，在本地终端按 Ctrl+C 才会停止发射。

### 运行环境

本机网关在 `configs/config.yaml` 配置以下字段。使用本机解释器时先加载 ROS 2 环境再启动网关。源码 API 镜像自带 ROS 2 Jazzy，容器内使用 native。

```yaml
ros2:
  runtime: native
  domain_id: 0
```

未安装 ROS 2 的开发机可选择 `runtime: docker`，由宿主网关调用 Docker CLI 启动预先安装的 `ros:jazzy-ros-core`。网关不会自动拉取镜像或切换运行方式。Docker 模式使用 host 网络和 UDP，Docker Desktop 与宿主机的 DDS 多播可能不通。可在同一 Docker 引擎中手动运行上述本地命令。

部署时仅将工作台允许成员读取的设备接入该域。域编号范围为 0 到 101，所有网关副本应使用相同配置。跨网络需配置 DDS 发现和数据传输，仅开放网页端口无法接收远端 DDS 消息。每个网关最多同时运行两个进程，单次订阅 1 至 3600 秒。启动计划有效 2 小时。网关失联超过 20 秒时，运行中的录制结算为中断，不自动重新订阅。按日志中的 `recording_id` 核对领取、订阅和结算。

## 设备通过 HTTP 上传

在「数据采集 → API 上传 → 新建上传录制」填写名称，复制生成的录制编号。设备设置 `PILAS_BASE_URL`、`PILAS_RECORDING_ID`，并将当前工作台任一有效 API Key 注入 `PILAS_API_KEY`。所有成员均可在「通用 → API Keys」复制完整 Key。平台管理员可创建 Key 并设置有效期。录制窗口为 24 小时，换 Key 续传保留分片进度和原到期时间。过期或已撤销的 Key 不可用。停用发起成员或删除录制会停止后续上传。设备不能直接登记数据集。生产环境使用 HTTPS，凭证不放入 URL、源码或日志。

所有操作向 `POST /v1/captures/{recording_id}` 提交 JSON，携带 `Authorization: Bearer $PILAS_API_KEY`。除 status 外的操作均须提供 `Idempotency-Key`。幂等键建议包含录制编号、操作、通道和片号。同一次写入在有效授权下用同键同参重试，24 小时内返回原回执，同键异参返回 409。所有报文包含 `op` 和 `capture_id`，后者限 1 至 80 个英文字母、数字、下划线或短横线，同一条录制始终使用相同编号。

| 操作   | 请求内容                                                         | 成功结果                                |
| ------ | ---------------------------------------------------------------- | --------------------------------------- |
| begin  | task、clock、streams，可提供 robot_type、device 和 RFC 3339 格式 recorded_at | 201，RECEIVING                          |
| part   | key、从 0 开始的 seq、start_ns、end_ns、samples、sha256、jsonl   | 200，返回片号、字节数和摘要             |
| status | 仅公共字段                                                       | 200，返回状态与各通道已确认片号半开区间 |
| finish | duration_ns、逐路 key / parts / samples 及空数组 gaps            | 200，SEALED                             |
| abort  | reason 固定为 OPERATOR_CANCELLED                                 | 200，ABORTED                            |

`robot_type` 为可选机型，最多 100 字符，写入 `meta/info.json`。同型号设备可使用同一机型，`device` 记录现场设备标识。省略机型时沿用设备标识。封存和转换遵循[七牛目录约定](product-prd.md#七牛云上只保存一份原视频)。

声明 1 至 32 个通道，每路填写唯一 key、kind、encoding、hz 和固定为 true 的 required。所有声明的通道都必须有数据。数值通道用 `jsonl` 和有序 fields（name、unit、dtype，支持 float32 和 float64），消息通道用 `cdr`、topic 和 message_type。同一录制内 topic 不可重复，反馈和指令须使用不同话题，每路数值轴名须唯一。下例为单路测力录制，完整可复制请求和回执见控制台「API 上传 → 查看接口文档与 cURL 示例」。

### 双机位示教示例

[下载 Python 示例](../frontend/public/samples/upload_demonstration.py)。脚本只上传已经记录的控制周期，不会向机器人发命令。在同一终端设置上面的三个环境变量后执行。

```bash
python3 upload_demonstration.py "把蓝色方块放进盒子" 20 < cycles.jsonl
```

第二个参数为实际频率 Hz。每行一个 JSON 对象，`t_ns` 为同一控制时钟下递增的相对纳秒。将 `front` 和 `wrist` 填为该周期已收到的两路 `sensor_msgs/msg/CompressedImage` 完整 CDR 的 Base64。实测值 `joints` 和绝对位置目标 `target` 各含六个数，顺序为 shoulder_pan、shoulder_lift、elbow_flex、wrist_flex、wrist_roll、gripper。示例中前五项为度，末项从闭到开为 0 至 100。其他设备请按实际轴声明名称、顺序与单位。

示例为短示范每周期每路发一片，最多 1024 帧。重试时使用相同内容。长示范应按下方协议合并多个周期到一片，压缩图像也要核对整条录制容量。

### Request 与 Response

所有操作共用相同的 URL。以下示例依次执行 `begin → part → status → finish`。将每个 Request 保存为对应的 JSON 文件。以 `begin.json` 为例，在同一终端中先生成这次写入的幂等键，再发送请求。

```sh
KEY=$(uuidgen)
```

```sh
curl --fail-with-body -sS "$PILAS_BASE_URL/v1/captures/$PILAS_RECORDING_ID" \
  -H "Authorization: Bearer $PILAS_API_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $KEY" \
  --data-binary @begin.json
```

下一次写入更换文件名并生成新键。重试同一次写入时保留原键和正文。查询 `status` 时省略 `Idempotency-Key`。

#### begin · 声明通道

**Request** · `begin.json`

```json
{
  "op": "begin",
  "capture_id": "trial-008",
  "task": "夹爪测力",
  "device": "gripper-01",
  "clock": "collector_monotonic",
  "streams": [
    {
      "key": "grip_force",
      "kind": "force",
      "encoding": "jsonl",
      "hz": 1,
      "required": true,
      "fields": [{ "name": "force", "unit": "N", "dtype": "float32" }]
    }
  ]
}
```

**Response** · `201 Created`

```json
{"capture_id":"trial-008","state":"RECEIVING"}
```

#### part · 上传分片

**Request** · `part.json`。下例在同一通道上传两个测力样本。

```json
{
  "op": "part",
  "capture_id": "trial-008",
  "key": "grip_force",
  "seq": 0,
  "start_ns": "0",
  "end_ns": "2000000000",
  "samples": 2,
  "jsonl": "{\"t_ns\":\"0\",\"values\":[2.1]}\n{\"t_ns\":\"1000000000\",\"values\":[2.8]}\n",
  "sha256": "44b1df4a689ea9da7d76bab3d83aedbea497fbd10154cee386be3707defb9058"
}
```

**Response** · `200 OK`。核对通道、片号、字节数和摘要后再清理设备端缓存。

```json
{
  "capture_id": "trial-008",
  "state": "RECEIVING",
  "key": "grip_force",
  "seq": 0,
  "bytes": 65,
  "sha256": "44b1df4a689ea9da7d76bab3d83aedbea497fbd10154cee386be3707defb9058"
}
```

#### status · 查询进度

**Request** · `status.json`

```json
{"op":"status","capture_id":"trial-008"}
```

**Response** · `200 OK`。`[[0,1]]` 表示已收到第 0 片，右端点不包含在内。

```json
{
  "capture_id": "trial-008",
  "state": "RECEIVING",
  "streams": [{"key":"grip_force","confirmed_ranges":[[0,1]],"samples":2}]
}
```

#### finish · 封存录制

**Request** · `finish.json`

```json
{
  "op": "finish",
  "capture_id": "trial-008",
  "duration_ns": "2000000000",
  "streams": [{"key":"grip_force","parts":1,"samples":2}],
  "gaps": []
}
```

**Response** · `200 OK`。封存后可在工作台登记数据集。

```json
{"capture_id":"trial-008","state":"SEALED","format":"LEROBOT_V3"}
```

#### abort · 放弃录制

仅在 `RECEIVING` 时使用，与 `finish` 二选一。已封存的录制不能通过此操作删除。

**Request** · `abort.json`

```json
{"op":"abort","capture_id":"trial-008","reason":"OPERATOR_CANCELLED"}
```

**Response** · `200 OK`

```json
{"capture_id":"trial-008","state":"ABORTED"}
```

### 分片校验与重试

每片 `jsonl` 为 UTF-8 字符串，每条样本以换行结束，摘要为原始字符串字节的 SHA-256 小写十六进制值。数值样本如 `{"t_ns":"0","values":[2.1]}`。所有相对纳秒值为非负十进制字符串，同通道严格递增，分片区间左闭右开且不能重叠。分片可乱序，已确认的片号不能覆盖。收到 `409 PARTS_MISSING` 先查询 status，补齐缺片后重试 finish。禁止将漏采伪装为已传完。

单个请求最多 16 MiB，单片原始文本最多 8 MiB、10 万行。单条录制存储的分片报文总计最多 256 MiB、4096 片。每位成员最多保留 32 条采集。已登记的原件在共享引用解除前不能删除。

## 采集输出

本节描述当前封存和下载格式。通道声明、原始纳秒和轴单位属于平台信息。目录、帧索引和深度特征见 [LeRobot v3.0 数据格式](lerobot.md)。现有接口尚未完成双向回读验收。

设备 API 的 finish 成功回执和封存后的 status 均返回 `format: "LEROBOT_V3"`。

ROS 2 和设备 API 共用封存流程。一次采集生成一份单 Episode 的 LeRobot v3 数据集。下载解压后根目录含 `meta/info.json`、`meta/stats.json`、`meta/tasks.parquet`、`meta/episodes/`、`data/` 及通道声明 `meta/streams.json`，有相机时另含 `videos/`。封存失败不会登记半成品。云端导入不经过这一步。

- 每路按相对纳秒排序。以最慢相机的标称频率为准，无相机用最高通道频率，取整并限制在 1 至 1000 FPS。仅观测时在共同时间区间内取最近样本。含动作时选最接近帧时刻的各路真实指令，图像与反馈取不晚于其中最早指令的最后一个样本。含动作时，从第一条到最后一条控制指令，任一路启动延迟、提前停止或中间空缺超过该路两个标称周期都会拒绝封存，指令区间外的预热不计入。指令距帧时刻或观测距决策时刻超过该路两个标称周期也拒绝封存。轨迹中 `pi_las.time_ns.<通道名>` 保存所选样本的相对纳秒，数值字段的 `pi_las_units` 保存原始单位。不同频率会导致样本复用或跳过，详情按封存后的帧回放，时间轴从首帧的 0 秒开始，接收器等待消息的时间不计入 Episode。每条录制最多生成 10 万帧，文件合计最多 256 MiB。
- 数值通道按声明顺序合并为 `observation.state`。仅将 ROS 2 订阅时勾选「写为动作指令」或设备 API 明确标记 `kind: "action"` 的数值通道写入 `action`。特征使用 float32，字段名含通道键。没有控制指令时省略动作列，不能直接用于要求动作标签的训练。
- ROS 2 关节状态按非空的位置、速度、力矩数组写入，关节顺序、维度和机位尺寸须保持一致。另支持 Float32、Float64、Twist、PoseStamped、WrenchStamped 和 IMU 数值。其他消息按通道写入 `observation.cdr.<key>` 字符串特征，可按 `meta/streams.json` 的类型解码 Base64 CDR。
- Image 支持 mono8、8UC1、rgb8、bgr8、rgba8 和 bgra8，CompressedImage 支持 JPEG 和 PNG。FFmpeg 按机位生成 H.264 MP4，特征名为 `observation.images.<key>`。空通道、无共同时间范围、无法解码或长度变化会阻止封存。

## 云目录格式识别

「新建数据集 → 云端目录」允许自动识别或指定预期格式。指定格式只约束预检结果，不能改变原件。目录中混合多种格式、声明与实际格式不一致或预检后对象变化都将阻止登记。现场上传的 JSONL 和 ROS 2 CDR 封存后，从对应的个人采集列表选择「登记数据集」。

| 格式                                                                        | 读取边界                                                                              |
| --------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| LeRobot                                                                     | 读取 V3 索引与轨迹分片，检查帧编号、时间、任务和向量，视频可选                        |
| [MCAP](https://mcap.dev/spec)                                               | 校验首尾记录、摘要偏移，统计记录在尾部窗口内时读取通道数、消息量与起止时刻            |
| ROS 1 bag                                                                   | 读取 V2.0 文件头的连接数、块数和索引位置                                              |
| ROS 2 清单                                                                  | 解析录制根下的 metadata.yaml，核对 MCAP 或 DB3 分片集合，读取声明的起点、时长和消息量 |
| [SQLite3](https://www.sqlite.org/fileformat2.html)                          | 核对 .db3 文件的页大小、页数、模式版本和根页结构，不执行 SQL                          |
| [HDF5](https://support.hdfgroup.org/documentation/hdf5/latest/_f_m_t3.html) | 读取超级块版本 0 至 3，核对 4 或 8 字节地址、文件长度和根组地址，不假设动作字段布局   |

预检原始容器时，每个文件最多读取 64 KiB 头部，较大的 MCAP 另读取 64 KiB 尾部，存储下载端须支持 HTTP Range。ROS 2 清单上限 1 MiB。多文件时仅显示首文件解析摘要或全局清单信息。容器检查无法证明传感器消息、数据集内部每个数组或每一帧均有效。

## 转换为 LeRobot V3

登记或换绑后，网关自动转换原始容器。进入「数据集」查看进度。转换完成后可直接查看轨迹或视频，工作流无需额外转换节点。临时故障可在详情重试，原件内容变更需要重新登记。转换产物保留原目录授权要求。云端已有 LeRobot V3 仍直接读取原目录。需要交付副本时，运行工作流后从结果页选择「存储与读取 → 导出 LeRobot 文件」。

| 云端输入        | 登记及转换要求                                                                                                                                                                                                          |
| --------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| LeRobot V3      | 直接引用已校验的目录。每个轨迹分片最多 128 MiB，状态和动作须为一维 float32 或 float64 向量。执行视频节点时还要有可读取的机位。                                                                                          |
| MCAP、ROS 2 DB3 | 消息采用 ROS 2 CDR。DB3 使用标准 `topics` 和 `messages` 表。提供了 `metadata.yaml` 时还会核对已声明的分片、消息量与话题。                                                                                               |
| ROS 1 bag V2.0  | 使用带索引的录制。支持未压缩、bz2 和 lz4 块，消息类型限 `std_msgs/Float32`、`std_msgs/Float64`、`geometry_msgs/Twist`。                                                                                                 |
| HDF5            | 每个根目录一份文件。读取 `/action`、`/observations/qpos`、`/observation.state` 中至少一列，接受等长的一维或二维数值轨迹。暂不支持图像。根属性或同目录的 `pi_las.json` 必须提供 1 至 1000 的整数帧率，两处提供时需一致。 |

原始容器每个录制根生成一个 Episode，分片合计不超过 128 MiB。ROS 录制最多 32 个话题、100 万条消息，各话题至少有两个不同的时间点。按话题内首末时间和样本数估算采样率，再按共同时间范围对齐，优先采用最慢相机的帧率，无相机时采用最高采样率。含动作时沿用上文的指令与观测配对规则。只将明确声明的动作写为 `action`，ROS 数值消息默认作为观测。工作流输出最多 10 万帧的限制按每个转换生成的 Episode 计算。

MCAP、DB3 和 ROS 1 bag 可在 `pi_las.json` 里用 `action_topics` 声明实际控制话题，例如 `{"task":"抓取方块","robot_type":"arm","action_topics":["/arm/command"]}`。话题必须存在、唯一且可解码为控制向量。未声明的反馈不会变成命令。HDF5 使用自身的 `/action`，不接受该选项。缺少真实任务的转换录制可预览，发布前须补齐任务并重新登记。

可在原始容器目录放置不超过 16 KiB 的 `pi_las.json`。下例为 10 Hz 的 HDF5 轨迹补充帧率、任务和设备类型。ROS 时钟取自录制消息。

```json
{ "fps": 10, "task": "抓取零件", "robot_type": "arm" }
```
