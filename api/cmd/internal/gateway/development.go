// 开发会话共同管理 Go 网关与唯一 Next.js 控制台。
package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/logging"
)

// developmentStack 保存统一控制台的监听地址和回环代理目标。
type developmentStack struct {
	gatewayURL string
	host       string
	port       string
}

// nextCLI 直接启动锁文件安装的 Next.js CLI，以便转发退出信号。
const nextCLI = "node_modules/next/dist/bin/next"

// newDevelopmentStack 在监听前验证开发地址和已安装的前端依赖。
func newDevelopmentStack(cfg config.Config) (developmentStack, error) {
	gatewayHost, gatewayPort, err := developmentAddress(cfg.ListenAddress)
	if err != nil {
		return developmentStack{}, fmt.Errorf("开发网关 listen_address: %w", err)
	}
	origin, err := url.Parse(cfg.ConsoleOrigin)
	if err != nil || origin.Scheme != "http" {
		return developmentStack{}, errors.New("本地控制台 console_origin 必须使用回环 HTTP")
	}
	host, port, err := developmentAddress(origin.Host)
	if err != nil {
		return developmentStack{}, fmt.Errorf("本地控制台 console_origin: %w", err)
	}
	if port == gatewayPort {
		return developmentStack{}, errors.New("开发网关与控制台必须使用不同端口")
	}
	if _, err := os.Stat(filepath.Join("frontend", nextCLI)); err != nil {
		return developmentStack{}, errors.New("本地控制台缺少 Next.js 依赖，请执行 make ui-install")
	}
	return developmentStack{
		gatewayURL: "http://" + net.JoinHostPort(gatewayHost, gatewayPort),
		host:       host,
		port:       port,
	}, nil
}

// developmentAddress 只允许固定数字端口及回环 IP；localhost 按 IPv4 绑定。
func developmentAddress(address string) (string, string, error) {
	host, port, err := net.SplitHostPort(address)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if host == "localhost" {
		host = "127.0.0.1"
	}
	if err != nil || !net.ParseIP(host).IsLoopback() || portErr != nil || number == 0 {
		return "", "", errors.New("必须指定回环地址和固定数字端口")
	}
	return host, strconv.FormatUint(number, 10), nil
}

// runFrontend 启动唯一控制台，不向子进程传递数据库连接或应用凭证。
func (d developmentStack) runFrontend(ctx context.Context) error {
	command := exec.CommandContext(ctx, "node", nextCLI, "dev", "--hostname", d.host, "--port", d.port)
	command.Dir = "frontend"
	command.Env = []string{"PILAS_GATEWAY_URL=" + d.gatewayURL}
	for _, key := range []string{"PATH", "HOME", "USER", "TMPDIR", "TERM", "LANG", "LC_ALL"} {
		if value, ok := os.LookupEnv(key); ok {
			command.Env = append(command.Env, key+"="+value)
		}
	}
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.Cancel = func() error {
		return command.Process.Signal(syscall.SIGTERM)
	}
	command.WaitDelay = shutdownTimeout
	started := time.Now()
	logger := logging.FromContext(ctx)
	logger.InfoContext(ctx, "gateway.console_starting")
	err := command.Run()
	if ctx.Err() != nil {
		logger.InfoContext(ctx, "gateway.console_stopped", "duration_ms", logging.DurationMS(started))
		return nil
	}
	failure := logging.ProcessFailure("nextjs", "run_console", err)
	if err == nil {
		err = errors.New("控制台意外退出")
	}
	return logging.Diagnose(err, failure)
}
