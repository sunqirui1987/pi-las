// 本文件声明共用的接入说明与派发策略，具体算子各自声明连接范围。
package las

const (
	// PolicyRevision 固定北京地域的 v1 协议，变更后须重新验证。
	PolicyRevision = "las-beijing-v1-results-v2"
	// SetupHint 说明凭证只由管理员配置。
	SetupHint = "管理员先在「平台管理 → 火山数据湖」配置 LAS API Key。网关按北京地域 v1 协议提交并注入密钥，调用时请勿在正文中填写上游版本或密钥。"
	// ExternalData 用于每次外发前的授权确认。
	ExternalData = "本次输入中的媒体地址、标注内容和处理参数将发送至火山数据湖（北京），SO-101 模板使用公开短片的限时读取链接。可能产生费用。请确认已授权访问。"
)
