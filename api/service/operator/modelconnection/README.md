# 模型连接与 HTTPS 传输

[connection.go](connection.go) 定义连接配置、凭证和安全错误。[transport.go](transport.go) 校验 HTTPS Base URL；实际拨号复核全部解析地址并按已校验的 IP 建连。传输禁止代理和重定向，限制请求时间及响应头大小。

管理员维护连接配置，仓储按任务固定修订读取凭证。该包不选择模型或定义推理协议。具体调用参考 [Chat Completions](../embodiedcaption/chatcompletions/README.md)；[媒体地址检查](media.go)由视频标注和 LAS 共用，调用方按契约明确是否允许 HTTP 媒体链接。
