// Package main 按工作台清理数据集、工作流、算子任务和训练记录。
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/store"
	"golang.org/x/term"
)

func main() {
	path := config.DefaultPath
	if len(os.Args) == 2 && os.Args[1] == "--installed" {
		path = "/config/config.yaml"
	} else if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "用法：pi-las cleandata")
		os.Exit(2)
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprintln(os.Stderr, "请在交互终端执行 pi-las cleandata。")
		os.Exit(2)
	}
	if err := run(path, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("数据集、工作流、算子任务和训练记录已清空。")
}

// localTarget 按实际驱动解析的主机和备用主机检查目标，确认时不输出连接串。
func localTarget(dsn string) (string, error) {
	cfg, err := pgx.ParseConfig(dsn)
	local := func(host string) bool { return host == "localhost" || net.ParseIP(host).IsLoopback() }
	invalid := errors.New("源码版仅支持本机 PostgreSQL 开发库")
	if err != nil || !local(cfg.Host) || cfg.Database == "" {
		return "", invalid
	}
	for _, other := range cfg.Fallbacks {
		if !local(other.Host) || other.Host != cfg.Host || other.Port != cfg.Port {
			return "", invalid
		}
	}
	return fmt.Sprintf("%s:%d/%s", cfg.Host, cfg.Port, cfg.Database), nil
}

func run(path string, input io.Reader, output io.Writer) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("请检查配置文件，不能使用链接")
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	target := "当前安装实例"
	if path != "/config/config.yaml" {
		target, err = localTarget(cfg.DatabaseURL)
		if err != nil {
			return err
		}
	}
	fmt.Fprintf(output, "将清空 %q 中的数据集、工作流、算子任务和训练记录。\n保留账号、会话、API Key、平台配置、采集记录和七牛云文件。此操作不可撤销，请输入 cleandata 确认：", target)
	line, err := bufio.NewReader(io.LimitReader(input, 32)).ReadString('\n')
	if err != nil || line != "cleandata\n" {
		return errors.New("已取消。")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	db, err := model.InitDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer model.CloseDB(db)
	if err := migration.Check(ctx, db); err != nil {
		return err
	}
	return store.NewDatabase(db).ClearData(ctx)
}
