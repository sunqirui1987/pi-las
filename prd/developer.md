# 开发者接入 · REST API 与 Python SDK

设备端通过 HTTP 上传录制，业务服务通过 REST API 提交算子任务，训练机通过 Python SDK 读取已发布的数据。三者共用工作台 API Key。

| 接入任务 | 接口 | 成功响应 |
| --- | --- | --- |
| [上传录制](hardware-api.md#设备通过-http-上传) | `POST /v1/captures/{recording_id}` | `201` 开始录制，`200` 返回分片进度或封存结果 |
| [提交算子](#quickstart) | `POST /v1/operators/submit` | `202` 返回任务编号 |
| [查询结果](#poll) | `POST /v1/operators/poll` | `200` 返回任务状态，成功时包含输出 |
| [读取版本](../docs/training.md#manifest) | `GET /v1/training/{plan_id}/manifest` | `200` 版本清单 |
| [读取索引和分片](../docs/training.md#shards) | `GET /v1/training/{plan_id}/{alias}/{part}` | `200` 完整内容或 `206` 指定字节范围 |
| [下载接入示例](../docs/training.md#kit) | `GET /v1/training/{plan_id}/kit` | `200` ZIP 示例包 |

[Python SDK](#python-sdk) · [算子输入与输出](#operators) · [错误处理](#errors)

采集的 `robot_type`、控制通道和任务声明见[设备协议](hardware-api.md)。训练索引通过分片编号引用视频和可选评分表。主轨冲突选择、清空状态和深度单位见[训练读取协议](../docs/training.md#manifest)。数据结构见[LeRobot v3.0 示例](lerobot.md)。设备和训练程序均无需持有七牛凭证。

## 统一 API Key

平台管理员在「通用 → API Keys」创建和撤销工作台通用 Key。同一工作台的所有成员都可查看和复制完整 Key。Key 默认 90 天有效，创建时可选 1 至 3650 天。新 Key 以 `sk-pilas-` 开头，共 41 字符。任一有效 Key 都能调用当前工作台的全部客户 API，设备上传和训练取数可直接更换 Key。算子提交和查询同一任务需使用原 Key。网页登录与程序调用独立，程序 Key 不能调用控制台内部接口。已有客户 JWT 在到期或撤销前继续可用。

将 `PILAS_BASE_URL` 设为可访问的工作台根地址，不带 `/v1` 或末尾斜杠。Docker 本机默认 `http://127.0.0.1:13000`，远程使用 HTTPS。通过密钥管理工具注入 `PILAS_API_KEY`。示例只引用环境变量，请勿把真实 Key 写入代码。

| 请求头 | 何时使用 | 值 |
| --- | --- | --- |
| `Authorization` | 所有请求 | `Bearer $PILAS_API_KEY` |
| `Content-Type` | POST | `application/json` |
| `Idempotency-Key` | 提交算子、录制写入 | 每次新操作生成一个非空键，最多 128 字节。查询任务和录制状态无需此头 |

写入响应丢失时，保留原 Key、幂等键和请求体重试。24 小时内同键同参返回原回执，同键异参返回 `409`。不要把凭证放入 URL、源码或日志。

<a id="quickstart"></a>

## 提交算子

`POST /v1/operators/submit`

以下示例检查公开视频中的黑屏区间。管理员需先[配置火山 LAS](../docs/operators.md#las)。执行示例会向外部服务提交视频链接，可能产生费用。命令使用 Bash、curl、jq 和 uuidgen。

### Request

`operator_id` 是[算子标识](#operators)，`data` 是对应的业务输入，两个字段都必填。整个请求最多 544 KiB，`data` 最多 512 KiB。模型服务凭证由网关注入。

为这一次提交生成幂等键。重试时跳过此步。

```sh
unset TASK_ID
KEY=$(uuidgen)
```

```sh
RECEIPT=$(curl --fail-with-body -sS "$PILAS_BASE_URL/v1/operators/submit" \
  -H "Authorization: Bearer $PILAS_API_KEY" \
  -H "Idempotency-Key: $KEY" \
  -H "Content-Type: application/json" \
  --data-binary @- <<'JSON'
{
  "operator_id": "las_embodied_precheck",
  "data": {
    "inputs": [{
      "id": "video1",
      "type": "input_video",
      "video_uri": "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_precheck/v1/black_screen_10s.mp4"
    }],
    "preset_checks": [{"type": "video_basic_v2", "include": ["blackScreen"]}]
  }
}
JSON
) && TASK_ID=$(printf '%s' "$RECEIPT" | jq -er '.metadata.task_id')
printf '%s\n' "$RECEIPT"
```

### Response · 202 Accepted

```json
{
  "metadata": {
    "task_id": "task_0123456789abcdef0123456789abcdef",
    "task_status": "PENDING",
    "business_code": "0",
    "error_msg": "",
    "submit_time": "2026-12-30T08:00:00Z"
  }
}
```

保存 `metadata.task_id`。`202` 表示网关已受理任务，后续使用该编号查询进度。

<a id="poll"></a>

## 查询算子结果

`POST /v1/operators/poll`

### Request

确认提交成功后，在同一终端执行。`operator_id` 与提交时一致，`task_id` 取自受理回执。两个字段都是必填字符串。

```sh
jq -n --arg task "$TASK_ID" \
  '{operator_id:"las_embodied_precheck", task_id:$task}' |
  curl --fail-with-body -sS "$PILAS_BASE_URL/v1/operators/poll" \
    -H "Authorization: Bearer $PILAS_API_KEY" \
    -H "Content-Type: application/json" --data-binary @-
```

### Response · 200 OK

HTTP `200` 表示查询成功。根据 `metadata.task_status` 决定下一步。

| 状态 | 客户端行为 |
| --- | --- |
| `PENDING`、`RUNNING` | 等待数秒再查询同一任务。网络中断后继续 Poll |
| `COMPLETED` | 停止轮询，读取 `data` |
| `FAILED`、`TIMEOUT` | 停止轮询，记录 `business_code`、`error_msg` 和任务编号。遇到 `MODEL_RESULT_UNKNOWN` 先核对上游执行记录，重新提交可能重复计费 |

成功响应节选如下。`interval_seconds` 的每一对数值表示异常起止秒数。参阅[完整业务输出](../api/service/operator/las/precheck/examples/output.json)。

```json
{
  "metadata": {
    "task_id": "task_0123456789abcdef0123456789abcdef",
    "task_status": "COMPLETED",
    "business_code": "0",
    "error_msg": "",
    "submit_time": "2026-12-30T08:00:00Z",
    "end_time": "2026-12-30T08:00:12Z"
  },
  "data": {
    "preset_checks": [{
      "type": "video_basic_v2",
      "items": [{"name": "blackScreen", "status": "flagged", "interval_seconds": [[0, 10]]}]
    }]
  }
}
```

<details>
<summary>查看任务超时的 200 响应</summary>

终态包含 `end_time`。失败和超时回执没有 `data`，业务错误信息在 `metadata` 内。

```json
{
  "metadata": {
    "task_id": "task_abcdef0123456789abcdef0123456789",
    "task_status": "TIMEOUT",
    "business_code": "TIMEOUT",
    "error_msg": "算子任务执行超时",
    "submit_time": "2026-12-30T08:00:00Z",
    "end_time": "2026-12-30T08:05:00Z"
  }
}
```

</details>

<a id="operators"></a>

## 算子输入与输出

Request 列给出提交时的 `data`。视频标注和质检示例的 `model_name` 需替换为可用模型。Response 列的前三项是 `data.final_summary` 解码后的对象，使用 `jq '.data.final_summary | fromjson'` 提取。其余三项直接读取 `data`。

| 算子 | `operator_id` | Request | Response |
| --- | --- | --- |
| 交互物品识别 | `embodied_object_recognition` | [输入](../api/service/operator/embodiedcaption/objectrecognition/examples/input.json) | [解码后的标注](../api/service/operator/embodiedcaption/objectrecognition/examples/output.json) |
| 动作时序标注 | `embodied_action_timeline` | [输入](../api/service/operator/embodiedcaption/actiontimeline/examples/input.json) | [解码后的标注](../api/service/operator/embodiedcaption/actiontimeline/examples/output.json) |
| 候选 SOP 匹配 | `embodied_sop_timeline` | [输入](../api/service/operator/embodiedcaption/soptimeline/examples/input.json) | [解码后的标注](../api/service/operator/embodiedcaption/soptimeline/examples/output.json) |
| 标注质检 | `embodied_annotation_quality_check` | [输入](../api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/input.json) | [业务输出](../api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json) |
| 具身数据预检 | `las_embodied_precheck` | [输入](../api/service/operator/las/precheck/examples/input.json) | [业务输出](../api/service/operator/las/precheck/examples/output.json) |
| 视觉深度估计 | `las_video_depth` | [输入](../api/service/operator/las/depth/examples/input.json) | [业务输出](../api/service/operator/las/depth/examples/output.json) |

[视频标注参数](../docs/operators.md#三个视频标注算子) · [LAS 媒体与检查项](../docs/operators.md#las) · [标注质检模板](../docs/operators.md#annotation-quality)

动作时序的成功回执中，解析 `data.final_summary` 后，每个动作段的 `segments[].subtask` 必须是非空指令，最多 1024 个 UTF-8 字节，不含空字符。可选 `segments[].subtask_start` 表示指令提前生效的原视频秒数，省略时跟随 `start`。取值下界为上一段 `end`，首段为分析窗口起点，上界为本段 `start`，两端均可取。只有准备阶段可确认操作目标时才提前。每条指令延续至下一条指令生效或示范结束，观察结束时间保持原值。缺失、空白或无效指令使整条任务以 `OPERATOR_OUTPUT_INVALID` 失败。没有可辨认动作时允许 `segments: []`。`description` 记录可见结果。片段质检会同时核对这两项。工作流保留允许共享的输出摘要，参见[算子如何参与训练](../docs/training.md#算子如何参与训练)。

## Python SDK

`pilas_dataset` 提供训练数据读取、分片缓存和动作窗口。设备上传和算子任务直接使用上面的 HTTP 接口。

在「发布训练 → 调用数据集」复制发布编号，设置为 `PILAS_PLAN`。训练机使用 Python 3.10+，安装工作台提供的 SDK。

```sh
python -m pip install "pilas-dataset[video] @ $PILAS_BASE_URL/sdk/pilas_dataset-0.7.0-py3-none-any.whl"
```

```python
import os
from pilas_dataset import StreamingPlan

plan = StreamingPlan(os.environ["PILAS_BASE_URL"], os.environ["PILAS_PLAN"])
print(plan.manifest["revision"])
for episode in plan.episodes("train"):
    frame = episode.frame(0, cameras=[])
    print(episode.length, frame.timestamp)
    break
```

训练机也可用 `plan.export_lerobot("pilas-data")` 在新目录生成该版本的标准训练数据。[划分和导出](../docs/training.md#按发布版本导出)。初始化只读取清单。示例输出版本修订、首条训练示范的帧数和首帧时间。`cameras=[]` 跳过视频，省略该参数会读取全部机位。

[本地双机位试读](../docs/guide.md#本地试读) · [PyTorch 组批与训练器映射](../sdk/python/README.md#2-在自己的训练代码中读取) · [直接用 HTTP 读取分片](../docs/training.md#shards)

<a id="errors"></a>

## 错误处理

请求被拒绝时，网关返回 HTTP 错误码和 JSON。以下是提交时缺少幂等键的 `400` 响应示例。

```json
{
  "code": "INVALID_INPUT",
  "message": "必须提供一个不超过 128 字节的幂等键",
  "field": "Idempotency-Key",
  "request_id": "req_0123456789abcdef0123456789abcdef",
  "retryable": false
}
```

| HTTP | 处理方式 |
| --- | --- |
| `400`、`422` | 按 `field` 和 `message` 修正请求。`field` 仅在能定位字段时返回 |
| `401` | 检查程序 API Key 是否过期、已撤销或误用了登录 JWT |
| `403`、`404` | 检查工作台、资源授权、外发路径和编号。查询任务需使用原调用者身份 |
| `409` | 按 `code` 区分幂等冲突、缺片和来源修订变化。缺片先查询进度，来源变化需重新预检 |
| `5xx` | 保存 `request_id` 便于排查。结合 `retryable` 和操作类型决定是否退避重试 |

网关在 `X-Request-ID` 响应头中返回请求编号。已受理任务的执行失败通过 [Poll 回执](#poll) 返回，使用任务编号排查。
