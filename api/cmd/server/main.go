// Package main 解析网关命令的参数，并将进程信号交给服务生命周期。
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sunqirui1987/pi-las/api/cmd/internal/gateway"
	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/logging"
)

// main 将退出信号交给服务生命周期，并报告启动或清理失败。
func main() {
	configPath := flag.String("config", config.DefaultPath, "YAML 配置文件")
	force := flag.Bool("force", false, "停止占用本地开发端口的同用户 Go 网关")
	dev := flag.Bool("dev", false, "同时启动统一控制台")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := logging.New(os.Stderr).With("process", "gateway")
	ctx = logging.WithLogger(ctx, logger)
	started := time.Now()
	logger.InfoContext(ctx, "gateway.starting", "development", *dev, "force", *force)
	if err := gateway.Run(ctx, *configPath, *force, *dev); err != nil {
		attrs := append(logging.ErrorAttrs(err), slog.Float64("duration_ms", logging.DurationMS(started)))
		logger.LogAttrs(ctx, slog.LevelError, "gateway.failed", attrs...)
		os.Exit(1)
	}
	logger.InfoContext(ctx, "gateway.stopped", "duration_ms", logging.DurationMS(started))
}
