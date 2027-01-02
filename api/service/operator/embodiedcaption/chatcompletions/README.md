# Chat Completions 视频模型

[VideoModel](model.go) 实现 `VideoInference`，按任务的工作台和固定修订获取连接凭证，再向配置的 HTTPS Base URL 的 `/chat/completions` 发送一次非流式请求。网关注入 [modelconnection](../../modelconnection/README.md) 提供的受控传输。

请求准备好后，先用 `BeforeDispatch` 提交派发标记，再发送。受控传输总等待预算为 5 分钟，包含读完限长正文。明确拒绝或读完但无效的响应使用 `ErrDispatchFinal`；未收到响应头和收到后正文中断分别诊断，结果不明时由任务服务结算且不重发。HTTP 401 仅从限长响应中识别已知的禁用 Key 机器码；未知码仍按状态提示。日志记录阶段、耗时、状态和可用字节数；只在成功任务回执中发布经过校验的业务结果。

标注和质检（含纯文本模板）要求模型支持 `response_format: {"type":"json_object"}`。回复须是单个 JSON 对象，拒绝代码围栏、重复键和额外正文。模型拒绝请求时按原任务结算，不降级重发。

支持同一视频协议的模型共用本实现，由 `model_name` 指定。媒体地址检查、提示词和标注内容校验由[共享视频任务及场景](../README.md)负责。
