# 算子输入与输出

[返回开发者接入](../prd/developer.md) · [视频标注](#三个视频标注算子) · [视频预检与深度估计](#las) · [标注质检](#annotation-quality)

算子输入发往 `POST /v1/operators/submit`。在工作台在线测试时只填写 `data`。查询任务完成后，在响应的 `data` 中读取对应输出。

## 三个视频标注算子

视频可来自任意公网 HTTPS 域名，无需登记域名。使用模型可直接读取的视频链接，端口为 443，可保留有效的签名查询参数。网关在派发前检查 DNS，仅向配置的模型发送原链接，不下载视频。实际读取时，模型服务必须约束抓取及重定向目标为公网 HTTPS。

在「大模型配置」填写支持视频的 OpenAI 兼容 HTTPS Base URL 和 API Key。平台调用 `POST {base_url}/chat/completions` 并注入凭证。模型须支持 `messages[].content[]` 的 `video_url` 项（包含 `url`、`fps` 和实际提交的 `start`、`end`、`media_resolution`），执行采样和时间窗约束，返回 `finish_reason: "stop"` 的文本。每个任务发起一次模型请求，限 5 分钟；视频格式、大小和时长由模型决定。

使用 Modelink 时，Base URL 填 `https://api.modelink.ai/v1`。漏写 `/v1` 会请求不存在的路径；不要在 Base URL 中再填 `/chat/completions`。要给视频标注和质检示例预填豆包模型，可将默认视频模型设为 `bytedance/doubao-seed-2-1-pro`，并用有调用权限的 Modelink API Key 验证。

在各详情页的「在线测试」直接编辑请求的 `data` JSON。三个场景预填同一段双臂清理桌面的公开视频，模型 ID 取自平台配置。三个场景都内置标注提示词和输出约束。任一成员可点击「运行测试」，在弹窗确认本次外发后直接运行。

| 算子                                       | 专属输入                                                                                      | `final_summary` 解码结果                                                                                                             |
| ------------------------------------------ | --------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| 交互物品识别 `embodied_object_recognition` | 必填 `view`：双腕水平拼接 `dual_wrist`、单路头戴 `head_mounted` 或单路固定机位 `fixed_camera` | `objects` 按类别分组；实例含 `id`、`name`、`description`、`interactions`；交互含 `start`、`end`、`arm`、`evidence`。同一实例复用编号 |
| 动作时序标注 `embodied_action_timeline`    | 可选 `prompt_context`，提供实例编号或 skill 词表                                              | `task_description`、`segments`；每段含 `start`、`end`、`skill`、`description` 和根据视频自动生成的非空子任务指令 `subtask`，排序且不重叠                                          |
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

动作时序算子根据实际画面生成简体中文的 `task_description`、`description` 和 `subtask`。`skill` 默认使用中文动词，明确指定的技能词表保留原标签。任务描述保存在算子输出中，录制的总任务仍按原始 `task_index` 读取。每段的 `start` 和 `end` 必须为数字秒，按起点升序，允许空档，不能重叠。技能名最多 128 字节，说明和指令各最多 1024 字节，分段数组最多 128 段且不超过 64 KiB。无明确动作时 `segments` 为 `[]`。

```json
{
  "operator_id": "embodied_action_timeline",
  "data": {
    "fps": 1,
    "model_name": "bytedance/doubao-seed-2-1-pro",
    "prompt_context": "技能词表：夹取（夹取并抬离桌面）、移动（调整垃圾桶位置或搬运物品）、递交（同一物品从一侧夹爪转交另一侧）、松开（松夹后物品自由下落）。",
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

网关调用北京地域的 v1 接口。管理员在「平台管理 → 火山数据湖」配置 `LAS_DEFAULT_API_KEY`。成员在「在线测试」逐次确认外发，实际调用可能产生云服务费用。更换密钥后新任务直接使用新连接。请在相关任务结束后再轮换，在途任务固定使用提交时的连接修订。

调用方式见[提交和查询](../prd/developer.md#quickstart)。只提交 `operator_id` 与 `data`，不要传 `operator_version` 或 LAS 密钥。在线测试框只填 `data` 的值。单份输入或结果最多 512 KiB。媒体输入仅支持公网 HTTPS 直链，须在排队和执行期间保持可读。文件大小、解码、标定几何和源时长由 LAS 实测。在线测试可将本地文件上传至共享录制空间，上传成功后自动填入 HTTPS 地址。工作节点可绑定包含授权地址的 JSON，不会自动转存本地片段。

### 具身数据预检

[预检规则](https://docs.volcengine.com/docs/lake-ai-service/embodied-data-precheck?lang=zh)支持普通视频、MCAP 和 IMU CSV 的内置检查。单独检查 IMU 时用 `input_imu`、`imu_uri`，只选 `imu_quality`。多视频或 MCAP 需显式设置 `views`。省略 `preset_checks` 默认运行基础画质组，显式指定时至少选择一组。云端限制每分钟提交 60 次、查询 120 次，并发 10。以下示例检查黑屏，结果中的 `items` 包含状态与异常时间区间。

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

[视觉深度估计模板](https://docs.volcengine.com/docs/lake-ai-service/visual-depth-estimation?lang=zh)只接受公网 HTTPS 输入。单目需要内参时用 `depth_intrinsics`。双目使用 `stereo_standard`，提供 `paras.input` 中的相机状态和标定，并在 `paras.output` 至少启用深度或视差。分离输入依次传左右地址，拼接输入传一个地址并设置 `paras.input.video_layout` 的 packed 模式和左右裁剪区域。下载 `data.artifacts[].url` 的时限为 24 小时。

```json
{
  "operator_id": "las_video_depth",
  "data": {
    "camera_type": "monocular",
    "video_url": "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_video_depth/mono/29c06e48-e178-421a-8c22-44b88884bd4e.mp4",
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

`embodied_annotation_quality_check` 的五个模板都必须在 `data.model_name` 中填写平台大模型连接支持的模型 ID，最多 128 个字符。视频模板需要视频理解能力，统计模板需要文本生成能力。在线测试会预填管理员设置的默认模型，可在「模型 ID」中修改。未设置默认模型时手动填写。API 调用也必须显式提供此字段。使用平台 Submit 和 Poll，凭证由服务端注入。无需配置 LAS，客户端不得提交密钥。公开电路板样片由对象存储提供，仅用于演示。

| 模板 | 数据 | 处理方式 |
| --- | --- | --- |
| `action_timeline` | 一段 HTTPS 视频、按原顺序排列的片段 | 本地检查时间重叠、乱序、空隙和已知时长，模型复核动作边界、漏切和多切 |
| `segment_description` | 一段 HTTPS 视频和单片段或片段列表 | 逐段核对主体、工具、对象、状态和描述 |
| `video_annotation` | 一段 HTTPS 视频和任务描述或业务规则 | 核对整段任务，允许仅提交非空 `audit_rule` |
| `batch_report` | `inputs.batch.results` 数组，每项含唯一 `case_id` 和 `audit_result.verdict` | 本地汇总 1 至 2000 条案例，仅将汇总交给模型解读 |
| `hand_pose` | `inputs.fps` 和按 `source_frame_index` 递增的 `inputs.frames`，每帧含 `hands` 数组，每只手有 `track_id` | 本地定位两次出现之间的轨迹缺帧，模型解读缺帧区间。可设 `sampling_stride` 和 `minimum_missing_frames`，默认均为 1 |

输入和结果各限 512 KiB。批次和手部模板只接收内联数据，不直接处理 JSONL 地址、姿态清单、LeRobot 目录或网格。手部模板仅检查轨迹缺失，不推断三维姿态。视频模板仅接受模型可读的公网 HTTPS 直链。签名须覆盖任务排队与执行时间。结果随回执返回。

`inputs.annotation_format` 默认 `auto`。支持 `video_annotation`、`segment_annotation`、`segment_list`、`task_segment_list`。单片段须有秒数起止和描述，列表可省略起点，沿用上段终点，首段从零开始。最多三层、600 个叶子片段。视频资产 ID 默认为 `video`。核对任务结果标签时须填写 `audit_rule`，例如 `annotation.result` 为「完成」时使用 `options.annotation_label_map` 的 `{"完成":true,"未完成":false}`。标签表示标注者的主张，最终判定依据视频证据。

`inputs.options.review_mode` 可设 `fast`、`balanced` 或 `strict`，分别请求每秒 1、2、4 帧，默认 balanced。时间线 `check_items` 支持 `annotation_integrity`、`boundary_start`、`boundary_end`、`missing_split`、`extra_split`、`overlap_or_gap`、`contiguous_timeline`，默认全部。以下为单段输入，在线测试预填完整五段。

```json
{
  "operator_id": "embodied_annotation_quality_check",
  "data": {
    "model_name": "bytedance/doubao-seed-2-1-pro",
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

`COMPLETED` 表示执行完成。视频质检看 `data.result.verdict`，取值为 `PASS`、`REJECT` 或 `REVIEW`。证据不足时需人工复核。整段结论看 `video_result`，片段结论看 `segment_results`。每项保留证据，问题中 `source` 区分本地规则（`local`）和模型复核（`model`）。控制台的时间线示例按输入顺序展示全部五段，其中 board-03 用于演示漏切。其余模板也有对应的请求和结果示例。缺项、重复编号或无证据的模型回复会被判定为无效输出。统计模板请看 `batch_report` 或 `hand_pose_summary` 和 `summary`。

查询时使用 PI-LAS 返回的平台任务号，并保持原算子 ID 和令牌。查询临时失败可重查原任务。若回执为 `MODEL_RESULT_UNKNOWN`，先核对云端调用记录，避免重复计费。

```json
{
  "operator_id": "embodied_annotation_quality_check",
  "task_id": "替换为受理回执中的平台任务号"
}
```
