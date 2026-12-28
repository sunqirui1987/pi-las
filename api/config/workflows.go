// 本文件声明工作流在网关中的独立运行设置。
package config

// workflowSettings 显式控制台发起本地工作流运行，默认关闭。
type workflowSettings struct {
	Enabled bool `yaml:"enabled"`
}
