// YAML 文件是 Go 命令的唯一配置来源。解析失败时不输出原始内容。
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultPath 是从仓库根目录运行时使用的配置文件。
const DefaultPath = "configs/config.yaml"

// maxConfigBytes 限制配置文件为 1 MiB。
const maxConfigBytes = 1 << 20

// fileConfig 定义共享文件结构；各命令只返回自己使用的字段。
type fileConfig struct {
	ROS2             ROS2Settings      `yaml:"ros2"`
	DatabaseURL      string            `yaml:"database_url"`
	ListenAddress    string            `yaml:"listen_address"`
	AdminSetupDigest string            `yaml:"admin_setup_digest"`
	ConsoleOrigin    *string           `yaml:"console_origin"`
	TaskQueue        taskQueueSettings `yaml:"task_queue"`
	Admin            adminSettings     `yaml:"admin"`
}

// loadFile 严格读取一份 YAML，拒绝未知键、额外文档和空连接串。
func loadFile(path string) (fileConfig, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileConfig{}, errors.New("配置文件不存在，请参考 configs/config.example.yaml 创建配置")
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfigBytes {
		return fileConfig{}, errors.New("配置必须是小于或等于 1 MiB 的普通文件")
	}
	file, err := os.Open(path)
	if err != nil {
		return fileConfig{}, errors.New("无法打开配置文件")
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil || len(content) > maxConfigBytes {
		return fileConfig{}, errors.New("无法读取配置文件或配置超过 1 MiB")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	decoder.KnownFields(true)
	var cfg fileConfig
	if err := decoder.Decode(&cfg); err != nil {
		return fileConfig{}, errors.New("配置不是有效的 YAML 或包含未知字段，请参考 configs/config.example.yaml")
	}
	if err := decoder.Decode(new(yaml.Node)); err != io.EOF {
		return fileConfig{}, errors.New("配置文件必须只包含一份 YAML 文档")
	}
	cfg.DatabaseURL = strings.TrimSpace(cfg.DatabaseURL)
	if cfg.DatabaseURL == "" {
		return fileConfig{}, errors.New("配置缺少 database_url")
	}
	if cfg.AdminSetupDigest != "" {
		digest, err := hex.DecodeString(cfg.AdminSetupDigest)
		sameOrigin := cfg.ConsoleOrigin != nil && strings.TrimSpace(*cfg.ConsoleOrigin) == "same-origin"
		if err != nil || len(digest) != sha256.Size || !sameOrigin || cfg.Admin != (adminSettings{}) {
			return fileConfig{}, errors.New("管理员设置码摘要必须是 32 字节十六进制值，仅限 HTTPS 同源模式且不能预设账号")
		}
	}
	return cfg, nil
}
