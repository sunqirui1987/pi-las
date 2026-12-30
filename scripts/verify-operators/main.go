// 独立验收命令只读取一份本机私有配置，不启动网关或修改数据库。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/sunqirui1987/pi-las/scripts/acceptance"
	"gopkg.in/yaml.v3"
)

// main 将准备和验收失败传回 Make。
func main() {
	path := flag.String("config", "configs/acceptance.yaml", "私有验收配置")
	flag.Parse()
	if err := run(*path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run 拒绝多文档、未知字段和可被其他用户读取的配置，不输出解析原文。
func run(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return errors.New("无法打开验收配置")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return errors.New("验收配置须为不超过 1 MiB 的私有文件，请设置权限 0600")
	}
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	var cfg acceptance.Config
	if decoder.Decode(&cfg) != nil || decoder.Decode(new(any)) != io.EOF {
		return errors.New("验收配置需要一份字段正确的 YAML")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return acceptance.Run(ctx, cfg, nil, os.Stdout)
}
