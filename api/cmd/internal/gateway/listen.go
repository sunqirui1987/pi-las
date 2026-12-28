// HTTP 监听在服务装配完成后建立；端口接管仅用于显式指定的本地开发场景。
package gateway

import (
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// portRetryInterval 是接管时重新绑定的间隔。
const portRetryInterval = 100 * time.Millisecond

// listenHTTP 以实际 TCP 绑定判断冲突；默认不查进程，显式接管也只发送一次 SIGTERM。
func listenHTTP(ctx context.Context, address string, force bool) (net.Listener, error) {
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp", address)
	if !errors.Is(err, syscall.EADDRINUSE) {
		return listener, err
	}
	if !force {
		return nil, fmt.Errorf("HTTP 端口已占用（本地可使用 make run -- --force）: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, shutdownTimeout)
	defer cancel()
	if err := stopLocalListener(ctx, address); err != nil {
		return nil, err
	}
	return waitForListener(ctx, &config, address)
}

// stopLocalListener 只接受回环 IP 和数字端口，拒绝通配地址及无法确认的监听进程。
func stopLocalListener(ctx context.Context, address string) error {
	host, port, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	portNumber, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || !ip.IsLoopback() || portErr != nil || portNumber == 0 {
		return errors.New("--force 仅允许回环 IP 和固定数字端口")
	}
	address = net.JoinHostPort(ip.String(), strconv.FormatUint(portNumber, 10))
	command := exec.CommandContext(ctx, "lsof", "-nP", "-a", "-u", strconv.Itoa(os.Geteuid()), "-iTCP@"+address, "-sTCP:LISTEN", "-F0pn")
	output, err := command.Output()
	if err != nil {
		return errors.New("无法通过 lsof 确认当前用户的回环监听进程，请手动检查端口")
	}
	pid, err := localListenerPID(string(output), address)
	if err != nil {
		return err
	}
	if err := confirmGateway(ctx, pid); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("无法停止监听进程 PID %d: %w", pid, err)
	}
	return nil
}

// confirmGateway 读取占用者的 Go 构建元数据；不能确认包路径时不发送信号。
func confirmGateway(ctx context.Context, pid int) error {
	var executable string
	if runtime.GOOS == "linux" {
		executable = filepath.Join("/proc", strconv.Itoa(pid), "exe")
	} else {
		command := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "comm=")
		output, err := command.Output()
		if err != nil {
			return errors.New("无法确认端口占用者的可执行文件，已拒绝接管")
		}
		executable = strings.TrimSpace(string(output))
		if !filepath.IsAbs(executable) {
			return errors.New("无法确认端口占用者的可执行文件，已拒绝接管")
		}
	}
	info, err := buildinfo.ReadFile(executable)
	if err == nil && info.Path == "github.com/sunqirui1987/pi-las/api/cmd/server" {
		return nil
	}
	return errors.New("端口占用者不是可确认的 PI-LAS Go 网关，已拒绝接管")
}

// localListenerPID 识别 lsof 字段中的唯一进程和精确监听地址，不接受自身或模糊匹配。
func localListenerPID(output, address string) (int, error) {
	pid := 0
	matched := false
	for field := range strings.SplitSeq(output, "\x00") {
		field = strings.TrimPrefix(field, "\n")
		if field == "" {
			continue
		}
		switch field[0] {
		case 'p':
			candidate, err := strconv.Atoi(field[1:])
			if pid != 0 || err != nil || candidate <= 1 || candidate == os.Getpid() {
				return 0, errors.New("无法确认唯一的本地监听进程")
			}
			pid = candidate
		case 'n':
			if pid == 0 || field[1:] != address {
				return 0, errors.New("监听地址不匹配，已拒绝接管")
			}
			matched = true
		}
	}
	if !matched {
		return 0, errors.New("未找到精确匹配的回环监听进程")
	}
	return pid, nil
}

// waitForListener 限时重新绑定，确保实际拿到端口后才继续启动。
func waitForListener(ctx context.Context, config *net.ListenConfig, address string) (net.Listener, error) {
	ticker := time.NewTicker(portRetryInterval)
	defer ticker.Stop()
	for {
		listener, err := config.Listen(ctx, "tcp", address)
		if !errors.Is(err, syscall.EADDRINUSE) {
			return listener, err
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("HTTP 端口仍被占用: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}
