# Chat Completions 视频模型

[VideoModel](model.go) 实现 `VideoInference`，按任务的工作台和固定修订获取连接凭证，再向配置的 HTTPS Base URL 的 `/chat/completions` 发送一次非流式请求。网关注入 [modelconnection](../../modelconnection/README.md) 提供的受控传输。

请求准备好后，先用 `BeforeDispatch` 提交派发标记，再发送。明确拒绝或完整但无效的响应使用 `ErrDispatchFinal`；网络中断等无法确认的结果交由任务服务结算。错误与日志只使用安全分类和 HTTP 状态，不记录响应正文。

支持同一视频协议的模型共用本实现，由 `model_name` 指定。媒体地址检查、提示词和标注内容校验由[共享视频任务及场景](../README.md)负责。
