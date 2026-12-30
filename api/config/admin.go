// 管理员初始化配置仅由显式迁移命令使用；服务启动不要求提供凭证。
package config

import (
	"errors"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// AdminConfig 提供创建首个平台管理员所需的数据库连接和账号信息。
type AdminConfig struct {
	DatabaseURL string
	Email       string
	Name        string
	Password    string
}

// adminSettings 描述初始化命令使用的 YAML 字段。
type adminSettings struct {
	Email    string `yaml:"email"`
	Name     string `yaml:"name"`
	Password string `yaml:"password"`
}

// LoadMigration 读取连接信息与可选的初始化账号，不验证 HTTP 配置。
func LoadMigration(path string) (AdminConfig, error) {
	var file fileConfig
	var err error
	if path == "-" {
		file, err = decodeFile(os.Stdin)
	} else {
		file, err = loadFile(path)
	}
	if err != nil {
		return AdminConfig{}, err
	}
	cfg := AdminConfig{DatabaseURL: file.DatabaseURL}
	admin := file.Admin
	if admin == (adminSettings{}) {
		return cfg, nil
	}
	if strings.TrimSpace(admin.Email) == "" || strings.TrimSpace(admin.Name) == "" || strings.TrimSpace(admin.Password) == "" {
		return AdminConfig{}, errors.New("初始化管理员时须同时配置 admin.email、admin.name 和 admin.password；无需初始化时请移除 admin 段")
	}
	cfg.Email = admin.Email
	cfg.Name = admin.Name
	cfg.Password = admin.Password
	return cfg, nil
}

// MigrationInput 只将数据库连接与初始账号编码为一份管道配置，避免凭证进入命令行或磁盘。
func (c AdminConfig) MigrationInput() ([]byte, error) {
	return yaml.Marshal(fileConfig{
		DatabaseURL: c.DatabaseURL,
		Admin:       adminSettings{Email: c.Email, Name: c.Name, Password: c.Password},
	})
}
