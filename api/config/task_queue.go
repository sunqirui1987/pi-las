// 本文件校验网关共享任务池的并发数。
package config

import (
	"errors"

	"gopkg.in/yaml.v3"
)

const (
	defaultTaskConcurrency = 8
	maxTaskConcurrency     = 64
)

// taskQueueSettings 区分缺省并发和显式配置的无效零值。
type taskQueueSettings struct {
	Concurrency *workerCount `yaml:"concurrency"`
}

// workerCount 要求 YAML 使用整数，避免小数被解码器截断。
type workerCount int

// UnmarshalYAML 只接受整数节点，拒绝字符串和小数。
func (count *workerCount) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!int" {
		return errors.New("task_queue.concurrency 必须是整数")
	}
	var value int
	if err := node.Decode(&value); err != nil {
		return err
	}
	*count = workerCount(value)
	return nil
}

// concurrency 返回合法的单网关任务并发数。
func (settings taskQueueSettings) concurrency() (int, error) {
	if settings.Concurrency == nil {
		return defaultTaskConcurrency, nil
	}
	value := int(*settings.Concurrency)
	if value < 1 || value > maxTaskConcurrency {
		return 0, errors.New("task_queue.concurrency 必须是 1 到 64 之间的整数")
	}
	return value, nil
}
