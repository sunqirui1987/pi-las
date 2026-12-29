# 独立算子 API 接入

管理员签发的服务令牌可直接调用全部已发布算子。客户请求携带 `Authorization: Bearer <令牌>` 和 `Content-Type: application/json`。网关启动后提供以下接口。

| 操作   | 路径                        | 请求与响应                                                                        |
| ------ | --------------------------- | --------------------------------------------------------------------------------- |
| Submit | `POST /v1/operators/submit` | 发送 `operator_id` 与 `data`，带 `Idempotency-Key`；`202` 返回 `metadata.task_id` |
| Poll   | `POST /v1/operators/poll`   | 使用原令牌、`operator_id` 与 `task_id`；`200` 返回回执，仅 `COMPLETED` 有 `data`  |

提交的 `data` 必须符合算子声明的 JSON 类型，不能省略。类型错误返回 HTTP 400，任务不会入队。

未确认受理时，用原正文和原幂等键重试；取得任务号后，只在 `PENDING` 或 `RUNNING` 时隔数秒继续查询。常见 HTTP 错误：`400` 输入无效，`401` 认证失败，`403` 无权限或无获准路径，`404` 资源不存在或回执不在当前范围，`409` 同键异参。字段和状态定义见[算子设计](operator-design.md)。

<a id="quickstart"></a>

## 提交与查询示例

本例使用[具身数据预检](#las)的公开黑屏样片。管理员需配置 LAS。提交会调用外部服务，可能产生费用。设置 `PILAS_BASE_URL`（网关地址）与 `PILAS_API_KEY`（令牌）；示例使用 `curl`、`jq` 和 `uuidgen`。先生成键，再提交：

```sh
KEY=$(uuidgen)
```

```sh
RECEIPT=$(curl --fail-with-body -sS "$PILAS_BASE_URL/v1/operators/submit" \
  -H "Authorization: Bearer $PILAS_API_KEY" \
  -H 'Content-Type: application/json' -H "Idempotency-Key: $KEY" \
  --data '{"operator_id":"las_embodied_precheck","data":{"inputs":[{"type":"input_video","id":"video1","video_uri":"https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_precheck/v1/black_screen_10s.mp4"}],"preset_checks":[{"type":"video_basic_v2","include":["blackScreen"]}]}}') &&
  TASK_ID=$(printf '%s' "$RECEIPT" | jq -er '.metadata.task_id')
```

受理未确认时只重跑提交段，保留 `KEY`。取得 `TASK_ID` 后查询，完成后在 `data.preset_checks` 查看检测结果。

```sh
jq -n --arg task "$TASK_ID" \
  '{operator_id:"las_embodied_precheck",task_id:$task}' |
  curl --fail-with-body -sS "$PILAS_BASE_URL/v1/operators/poll" \
    -H "Authorization: Bearer $PILAS_API_KEY" \
    -H 'Content-Type: application/json' --data-binary @-
```

## 三个视频标注算子

视频可来自任意公网 HTTPS 域名，无需登记域名。使用模型可直接读取的视频链接，端口为 443，可保留有效的签名查询参数。网关在派发前检查 DNS，仅向配置的模型发送原链接，不下载视频。实际读取时，模型服务必须约束抓取及重定向目标为公网 HTTPS。

在「大模型配置」填写支持视频的 OpenAI 兼容 HTTPS Base URL 和 API Key。平台调用 `POST {base_url}/chat/completions` 并注入凭证。模型须支持 `messages[].content[]` 的 `video_url` 项（包含 `url`、`fps` 和实际提交的 `start`、`end`、`media_resolution`），执行采样和时间窗约束，返回 `finish_reason: "stop"` 的文本。每个任务发起一次模型请求，限 5 分钟；视频格式、大小和时长由模型决定。

使用 Modelink 时，Base URL 填 `https://api.modelink.ai/v1`。漏写 `/v1` 会请求不存在的路径；不要在 Base URL 中再填 `/chat/completions`。要给三个视频示例预填豆包模型，可将默认视频模型设为 `bytedance/doubao-seed-2-1-pro`，并用有调用权限的 Modelink API Key 验证。

在各详情页的「在线测试」直接编辑请求的 `data` JSON。三个场景预填同一段双臂清理桌面的公开视频，模型 ID 取自平台配置。三个场景都内置标注提示词和输出约束。任一成员可点击「运行测试」，在弹窗确认本次外发后直接运行。

| 算子                                       | 专属输入                                                                                      | `final_summary` 解码结果                                                                                                             |
| ------------------------------------------ | --------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| 交互物品识别 `embodied_object_recognition` | 必填 `view`：双腕水平拼接 `dual_wrist`、单路头戴 `head_mounted` 或单路固定机位 `fixed_camera` | `objects` 按类别分组；实例含 `id`、`name`、`description`、`interactions`；交互含 `start`、`end`、`arm`、`evidence`。同一实例复用编号 |
| 动作时序标注 `embodied_action_timeline`    | 可选 `prompt_context`，提供实例编号或 skill 词表                                              | `task_description`、`segments`；每段含 `start`、`end`、`skill`、`description`，排序且不重叠                                          |
| 候选 SOP 时序标注 `embodied_sop_timeline`  | 必填 `candidates`：非空且不重复的候选描述数组                                                 | `segments`；每段含 `start`、`end`、`description`，描述与候选逐字一致，无匹配时 `segments` 为 `[]`                                    |

`data` 共用必填项为 `video_url` 和 `model_name`。可选项：

- `query` 补充标注要求，结果仍须符合该算子的契约。
- `start` 默认 0；省略 `end` 表示到视频末尾。时间使用原视频时间轴的秒数；`fps` 默认 1，范围为 1/60～10。
- `media_resolution` 支持 `low`、`medium`、`high`、`xhigh`；`reasoning_effort` 支持 `minimal`、`low`、`medium`、`high`，所选模型须支持提交的档位。`clip_context` 可设为 `medium` 或 `long`，后者请求更长的前后文。

下列正文可发给 Submit。三个示例使用同一公开演示视频；如使用其他连接，请填写其支持的模型 ID。

```json
{
  "operator_id": "embodied_object_recognition",
  "data": {
    "fps": 1,
    "model_name": "bytedance/doubao-seed-2-1-pro",
    "query": "在固定单路画面中识别实际被夹爪操作的物品，重点区分浅色圆柱垃圾桶、各个塑料瓶和透明塑料盒。用可见颜色、瓶盖或标签区分同类实例；同一物品经双臂递交、掉落或再夹取仍使用原编号。分别记录可确认的接触、握持或位移区间和证据，无法判断机械臂时填 unknown。",
    "start": 0,
    "video_url": "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4",
    "view": "fixed_camera"
  }
}
```

```json
{
  "operator_id": "embodied_action_timeline",
  "data": {
    "fps": 1,
    "model_name": "bytedance/doubao-seed-2-1-pro",
    "prompt_context": "技能词表：Pick（夹取并抬离桌面）、Move（调整垃圾桶位置或搬运物品）、Handover（同一物品从一侧夹爪转交另一侧）、Drop（松夹后物品自由下落）。",
    "query": "沿原视频时间轴标注整段视频中双臂清理桌面的可确认动作，关注浅色圆柱垃圾桶、塑料瓶和透明塑料盒。区分夹取、搬运、递交和松夹；写清物品可见特征与参与的夹爪。仅在能看清落点时写明落入桶内或落到桶外；被遮挡时注明落点不明。跳过等待、无物移动和回位，不输出 None。",
    "start": 0,
    "video_url": "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4"
  }
}
```

```json
{
  "operator_id": "embodied_sop_timeline",
  "data": {
    "candidates": [
      "调整浅色圆柱垃圾桶在桌面上的位置",
      "从桌面夹起绿色塑料瓶",
      "将塑料瓶从一侧夹爪递交到另一侧夹爪",
      "松开夹爪并将塑料瓶投入桶内",
      "抓取透明长方形塑料盒",
      "松夹后塑料瓶落到桶外桌面"
    ],
    "fps": 1,
    "model_name": "bytedance/doubao-seed-2-1-pro",
    "query": "在整段视频里逐条匹配候选动作。递交需看到另一侧夹爪接住同一物品；桶内投放与桶外掉落需能确认落点，落点被遮挡时不匹配这两条。重复发生的候选分别记录，忽略未发生的候选。",
    "start": 0,
    "video_url": "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4"
  }
}
```

成功回执的 `data.final_summary` 是字符串，须再解码一次 JSON。只有上游报告相应信息时才返回 `video_duration`、`resolution`、`token_usages`。模型明确拒绝时，回执保留 `OPERATOR_FAILED` 并按上游 HTTP 状态提示检查模型能力、连接权限、视频格式或配额。HTTP 401 表示上游未接受当前 Key；上游明确返回 Key 已禁用时，须签发新 Key 并更新大模型配置，再以新幂等键提交。回执不包含第三方错误正文。`MODEL_RESULT_UNKNOWN` 表示外发结果未确认，平台不会自动重发；先按任务号核查，再决定是否发起新任务。

<a id="las"></a>

## 火山数据湖 LAS

网关调用北京地域的 v1 接口。管理员在「平台管理 → 火山数据湖」配置 `LAS_DEFAULT_API_KEY`，按需填写火山方舟 Ark API Key。成员在「在线测试」逐次确认外发，实际调用可能产生云服务费用。更换密钥后新任务直接使用新连接。请在相关任务结束后再轮换，旧任务不会改用新密钥续查。

客户沿用本页的 PI-LAS 服务令牌、幂等头和 Submit / Poll 路径。只提交 `operator_id` 与 `data`，不要传 `operator_version`、LAS 或 Ark 密钥。在线测试框只填 `data` 的值。单份输入或结果最多 512 KiB。输入地址应在排队和执行期间保持可读，TOS 需提前授予所需权限。文件大小、解码、标定几何和源时长由 LAS 实测。网关不下载或上传媒体。工作节点可绑定包含授权地址的 JSON，不会自动转存本地片段。

### 隐私信息打码

[隐私信息打码参数](https://docs.volcengine.com/docs/lake-ai-service/privacy-info-masking?lang=zh)支持一条 HTTP、HTTPS 或 TOS 视频。示例使用[处理前原片](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_privacy_blur/card.MOV)，可对照[打码后样片](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_privacy_blur/card_blurred.mp4)查看卡证和屏幕。原片为 1920 × 1080 的 H.265 视频，约 16.67 秒。页面上的对照样片可以同步播放，查看样片不会触发外发。

**输入与存储**

- 一次提交一个可完整解码且仅含一路视频流的文件。推荐 MP4、MOV 或 MKV，编码 H.264 或 H.265。最大 5 GiB（5,368,709,120 字节）、1,800 秒，每帧宽 × 高不超过 2,073,600 像素。
- 七牛云 Kodo 上的输入视频可在 `url` 中填写 LAS 可读取的 HTTP 或 HTTPS 下载直链。私有链接须在排队和处理期间保持有效。请勿提交七牛 AK、SK 或管理控制台地址。
- `output_tos_path` 必填。请把示例中的目录替换为 LAS 已获读写权限的火山 TOS 目录前缀，不能包含查询参数或片段。LAS 会创建任务子目录，无需填写文件名。仅检测也需要该目录。此处不能填七牛空间或下载链接。

**打码参数**

- `categories` 省略时处理全部六类。指定后仅处理所选类别，至少一项且不能重复。可选 `document`（纸质文档）、`shipping_label`（快递面单）、`screen`（屏幕）、`card`（卡证）、`code`（二维码和条形码）和 `license_plate`（车牌）。
- `render` 默认 `true`。高斯模糊强度 `blur_sigma_ratio` 范围为 (0, 0.25]，默认 0.04。例如原片短边为 1,080 像素，默认 sigma 为 43.2 像素。增大系数会加强模糊，不扩大掩码。设为 `render: false` 时跳过媒体渲染。

以下示例向 `POST /v1/operators/submit` 提交。在线测试只粘贴 `data` 内的对象。网关固定向上游发送 `operator_version: "v1"`。

```json
{
  "operator_id": "las_privacy_blur",
  "data": {
    "url": "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_privacy_blur/card.MOV",
    "categories": ["card", "screen"],
    "output_tos_path": "tos://your-bucket/privacy-results",
    "render": true,
    "blur_sigma_ratio": 0.04
  }
}
```

HTTP 202 且 `metadata.business_code` 为 `"0"` 表示已经受理。用返回的 `metadata.task_id` 替换下方示例编号，使用原令牌向 `POST /v1/operators/poll` 查询。

```json
{
  "operator_id": "las_privacy_blur",
  "task_id": "task_00000000000000000000000000000000"
}
```

仅在 `metadata.task_status` 为 `COMPLETED` 时读取以下示例中的 `data`。若为 `FAILED` 或 `TIMEOUT`，查看 `metadata.business_code` 和 `metadata.error_msg`，不要重复提交原任务。

```json
{
  "media_type": "video",
  "result_json": "tos://your-bucket/privacy-results/task-xxx/result.json",
  "output_tos_path": "tos://your-bucket/privacy-results/task-xxx/output.mp4"
}
```

`result_json` 是检测结果文件的地址。仅检测时 `output_tos_path` 为 `null`。如需将新结果保存在七牛云，先用有权限的 TOS 客户端读取上述文件，再上传至获准的 Kodo 目录并核对内容。Poll 只读回执，不触发跨云复制。

### 具身数据预检

[预检规则](https://docs.volcengine.com/docs/lake-ai-service/embodied-data-precheck?lang=zh)支持普通视频、MCAP、IMU CSV 和自定义视觉检查。单独检查 IMU 时用 `input_imu`、`imu_uri`，只选 `imu_quality`。多视频或 MCAP 需显式设置 `views`。自定义检查需要 Ark 密钥。省略 `preset_checks` 默认运行基础画质组，仅运行自定义规则时设为 `[]`。云端限制每分钟提交 60 次、查询 120 次，并发 10。以下示例检查黑屏，结果中的 `items` 包含状态与异常时间区间。

```json
{
  "operator_id": "las_embodied_precheck",
  "data": {
    "inputs": [
      {
        "id": "video1",
        "type": "input_video",
        "video_uri": "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_precheck/v1/black_screen_10s.mp4"
      }
    ],
    "preset_checks": [{ "type": "video_basic_v2", "include": ["blackScreen"] }]
  }
}
```

上述示例中，10 秒视频全程黑屏。Poll 返回的 `data.preset_checks[0].items[0]` 中，`status` 为 `flagged`，`interval_seconds` 为 `[[0, 10]]`。共检查 1 项，告警 1 项。任务执行成功与画质达标分别判断。顶层 `data.metrics` 中的 `duration_ms` 为 10000，无需再累加检查组时长。

### 视觉深度估计

[视觉深度估计模板](https://docs.volcengine.com/docs/lake-ai-service/visual-depth-estimation?lang=zh)只接受 HTTPS 或 TOS 输入。单目需要内参时用 `depth_intrinsics`。双目使用 `stereo_standard`，提供 `paras.input` 中的相机状态和标定，并在 `paras.output` 至少启用深度或视差。分离输入依次传左右地址，拼接输入传一个地址并设置 `paras.input.video_layout` 的 packed 模式和左右裁剪区域。下载 `data.artifacts[].url` 的时限为 24 小时，指定输出目录后还可按 `tos_url` 读取。

```json
{
  "operator_id": "las_video_depth",
  "data": {
    "camera_type": "monocular",
    "video_url": "tos://bucket/videos/input.mp4",
    "template": {
      "id": "depth",
      "paras": {
        "depth_mode": "relative",
        "quality": "high",
        "output_resolution": "720p",
        "start_frame": 0,
        "end_frame": 600,
        "frame_interval": 2,
        "include_visualization": true
      }
    }
  }
}
```

<a id="annotation-quality"></a>

## 具身标注质检

`embodied_annotation_quality_check` 通过「平台管理 → 大模型连接」调用 `bytedance/doubao-seed-2-1-pro`。该连接需具备视频理解和文本生成权限。成员可在「在线测试」选择示例，确认外发后直接运行。使用平台 Submit 和 Poll，凭证由服务端注入。无需配置 LAS 或 Ark，客户端不得提交密钥。公开电路板样片由对象存储提供，仅用于演示。

| 模板 | 数据 | 处理方式 |
| --- | --- | --- |
| `action_timeline` | 一段 HTTPS 视频、按原顺序排列的片段 | 本地检查时间重叠、乱序、空隙和已知时长，Seed 复核动作边界、漏切和多切 |
| `segment_description` | 一段 HTTPS 视频和单片段或片段列表 | 逐段核对主体、工具、对象、状态和描述 |
| `video_annotation` | 一段 HTTPS 视频和任务描述或业务规则 | 核对整段任务，允许仅提交非空 `audit_rule` |
| `batch_report` | `inputs.batch.results` 数组，每项含唯一 `case_id` 和 `audit_result.verdict` | 本地汇总 1 至 2000 条案例，仅将汇总交给 Seed 解读 |
| `hand_pose` | `inputs.fps` 和按 `source_frame_index` 递增的 `inputs.frames`，每帧含 `hands` 数组，每只手有 `track_id` | 本地定位两次出现之间的轨迹缺帧，Seed 解读缺帧区间。可设 `sampling_stride` 和 `minimum_missing_frames`，默认均为 1 |

输入和结果各限 512 KiB。批次和手部模板只接收内联数据，不直接处理 JSONL 地址、姿态清单、LeRobot 目录或网格。手部模板仅检查轨迹缺失，不推断三维姿态。视频模板仅接受模型可读的公网 HTTPS 直链。签名须覆盖任务排队与执行时间。结果随回执返回，不写 TOS。

`inputs.annotation_format` 默认 `auto`。支持 `video_annotation`、`segment_annotation`、`segment_list`、`task_segment_list`。单片段须有秒数起止和描述，列表可省略起点，沿用上段终点，首段从零开始。最多三层、600 个叶子片段。视频资产 ID 默认为 `video`。核对任务结果标签时须填写 `audit_rule`，例如 `annotation.result` 为「完成」时使用 `options.annotation_label_map` 的 `{"完成":true,"未完成":false}`。标签表示标注者的主张，最终判定依据视频证据。

`inputs.options.review_mode` 可设 `fast`、`balanced` 或 `strict`，分别请求每秒 1、2、4 帧，默认 balanced。时间线 `check_items` 支持 `annotation_integrity`、`boundary_start`、`boundary_end`、`missing_split`、`extra_split`、`overlap_or_gap`、`contiguous_timeline`，默认全部。以下为单段输入，在线测试预填完整五段。

```json
{
  "operator_id": "embodied_annotation_quality_check",
  "data": {
    "template_name": "action_timeline",
    "assets": [
      {
        "asset_id": "video",
        "kind": "video",
        "uri": "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_annotation_quality_check/v1/input.mp4"
      }
    ],
    "inputs": {
      "video_asset_id": "video",
      "annotation_format": "segment_list",
      "annotation": [
        {
          "segment_id": "board-03",
          "start": 7.7,
          "end": 21.933333,
          "description": "右手持续用棉签操作绿色电路板的细窄部位。"
        }
      ]
    }
  }
}
```

`COMPLETED` 表示执行完成。视频质检看 `data.result.verdict`，取值为 `PASS`、`REJECT` 或 `REVIEW`。证据不足时需人工复核。整段结论看 `video_result`，片段结论看 `segment_results`。每项保留证据，问题中 `source` 区分本地规则和 Seed。控制台的时间线示例按输入顺序展示全部五段，其中 board-03 用于演示漏切。其余模板也有对应的请求和结果示例。缺项、重复编号或无证据的模型回复会被判定为无效输出。统计模板请看 `batch_report` 或 `hand_pose_summary` 和 `summary`。

查询时使用 PI-LAS 返回的平台任务号，并保持原算子 ID 和令牌。查询临时失败可重查原任务。若回执为 `MODEL_RESULT_UNKNOWN`，先核对云端调用记录，避免重复计费。

```json
{
  "operator_id": "embodied_annotation_quality_check",
  "task_id": "替换为受理回执中的平台任务号"
}
```
