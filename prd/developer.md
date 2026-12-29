# 独立算子 API 接入

先由管理员在控制台验证对应算子并签发服务令牌。客户请求携带 `Authorization: Bearer <令牌>` 和 `Content-Type: application/json`。网关启动后提供以下接口。

| 操作   | 路径                        | 请求与响应                                                                        |
| ------ | --------------------------- | --------------------------------------------------------------------------------- |
| Submit | `POST /v1/operators/submit` | 发送 `operator_id` 与 `data`，带 `Idempotency-Key`；`202` 返回 `metadata.task_id` |
| Poll   | `POST /v1/operators/poll`   | 使用原令牌、`operator_id` 与 `task_id`；`200` 返回回执，仅 `COMPLETED` 有 `data`  |

提交的 `data` 必须符合算子声明的 JSON 类型，不能省略。类型错误返回 HTTP 400，任务不会入队。

未确认受理时，用原正文和原幂等键重试；取得任务号后，只在 `PENDING` 或 `RUNNING` 时隔数秒继续查询。常见 HTTP 错误：`400` 输入无效，`401` 认证失败，`403` 无权限或无获准路径，`404` 资源不存在或回执不在当前范围，`409` 同键异参。字段和状态定义见[算子设计](operator-design.md)。

## Hello World

在算子详情用 JSON 字符串验证 `hello_world`，无需模型连接。设置 `PILAS_BASE_URL`（网关地址）与 `PILAS_API_KEY`（令牌）；示例使用 `curl`、`jq` 和 `uuidgen`。先生成键，再提交：

```sh
KEY=$(uuidgen)
```

```sh
RECEIPT=$(curl --fail-with-body -sS "$PILAS_BASE_URL/v1/operators/submit" \
  -H "Authorization: Bearer $PILAS_API_KEY" \
  -H 'Content-Type: application/json' -H "Idempotency-Key: $KEY" \
  --data '{"operator_id":"hello_world","data":"Robo"}') &&
  TASK_ID=$(printf '%s' "$RECEIPT" | jq -er '.metadata.task_id')
```

受理未确认时只重跑提交段，保留 `KEY`。取得 `TASK_ID` 后查询，成功时 `data` 为 `["Hello, Robo!"]`。

```sh
jq -n --arg task "$TASK_ID" \
  '{operator_id:"hello_world",task_id:$task}' |
  curl --fail-with-body -sS "$PILAS_BASE_URL/v1/operators/poll" \
    -H "Authorization: Bearer $PILAS_API_KEY" \
    -H 'Content-Type: application/json' --data-binary @-
```

## 三个视频标注算子

视频可来自任意公网 HTTPS 域名，无需登记域名。使用模型可直接读取的视频链接，端口为 443，可保留有效的签名查询参数。网关在派发前检查 DNS，仅向配置的模型发送原链接，不下载视频。实际读取时，模型服务必须约束抓取及重定向目标为公网 HTTPS。

在「大模型配置」填写支持视频的 OpenAI 兼容 HTTPS Base URL 和 API Key。平台调用 `POST {base_url}/chat/completions` 并注入凭证。模型须支持 `messages[].content[]` 的 `video_url` 项（包含 `url`、`fps` 和实际提交的 `start`、`end`、`media_resolution`），执行采样和时间窗约束，返回 `finish_reason: "stop"` 的文本。每个任务发起一次模型请求，限 60 秒；视频格式、大小和时长由模型决定。

使用 Modelink 时，Base URL 填 `https://api.modelink.ai/v1`。漏写 `/v1` 会请求不存在的路径；不要在 Base URL 中再填 `/chat/completions`。要给三个视频示例预填豆包模型，可将默认视频模型设为 `bytedance/doubao-seed-2-1-pro`，并用有调用权限的 Modelink API Key 验证。

在各详情页的「在线测试」直接编辑请求的 `data` JSON。三个场景预填同一段双臂清理桌面的公开视频，模型 ID 取自平台配置。三个场景都内置标注提示词和输出约束。管理员点击「运行测试」，在弹窗确认本次外发后提交验证。模型连接、内置提示词或媒体安全策略的修订变化后，重验受影响的算子。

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
