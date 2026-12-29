// 本文件在隔离数据库和回环端口验证服务装配、故障退出与安全日志。
package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestGatewayLifecycle 确认空库拒绝、迁移后可访问、端口冲突和优雅退出。
func TestGatewayLifecycle(t *testing.T) {
	dsn := testdb.IsolatedURL(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	listener, err := listenHTTP(ctx, "127.0.0.1:0", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Error(err)
		}
	})
	addr := listener.Addr().String()
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	cfg := fmt.Sprintf("database_url: %q\nlisten_address: %q\ntask_queue:\n  concurrency: 1\n", dsn, addr)
	if err := os.WriteFile(path, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, path, false, false); err == nil || errors.Is(err, syscall.EADDRINUSE) {
		t.Fatal("未迁移时必须在监听前失败")
	}
	db, err := model.InitDB(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	migrationErr := migration.Apply(ctx, db)
	closeErr := model.CloseDB(db)
	if err := errors.Join(migrationErr, closeErr); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, path, false, false); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("没有拒绝端口冲突: %v", err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, path, false, false)
	}()
	client := http.Client{Timeout: time.Second}
	for {
		select {
		case err := <-done:
			t.Fatalf("网关提前退出: %v", err)
		case <-time.After(30 * time.Millisecond):
		}
		response, err := client.Get("http://" + addr + "/healthz")
		if err != nil {
			continue
		}
		if err := response.Body.Close(); err != nil {
			t.Error(err)
		}
		if response.StatusCode != http.StatusNoContent {
			t.Errorf("健康检查状态 %d", response.StatusCode)
		}
		break
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	again, err := listenHTTP(t.Context(), addr, false)
	if err != nil {
		t.Fatal("退出后端口未释放")
	}
	if err := again.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestDevelopmentStack 模拟控制台主动退出，校验代理配置并确认不透传数据库地址。
func TestDevelopmentStack(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := config.Config{ListenAddress: "localhost:8181", ConsoleOrigin: "http://127.0.0.1:3000"}
	for _, origin := range []string{
		"https://localhost:3000",
		"http://example.com:3000",
		"http://localhost:8181", cfg.ConsoleOrigin,
	} {
		invalid := cfg
		invalid.ConsoleOrigin = origin
		if _, err := newDevelopmentStack(invalid); err == nil {
			t.Fatal("接收了错误地址或缺失依赖")
		}
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join("frontend", nextCLI)), 0700); err != nil {
		t.Fatal(err)
	}
	script := `if (process.env.PILAS_GATEWAY_URL === "http://127.0.0.1:8181" && !process.env.PILAS_TEST_DATABASE_URL) {
  process.exitCode = 0
} else {
  process.exitCode = 1
}`
	if err := os.WriteFile(filepath.Join("frontend", nextCLI), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	stack, err := newDevelopmentStack(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PILAS_TEST_DATABASE_URL", "must-stay-private")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	listener, err := listenHTTP(ctx, "127.0.0.1:0", false)
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	err = serveStack(ctx, &http.Server{}, listener, stopObserver{stopped}, stack.runFrontend)
	if err == nil || !strings.Contains(err.Error(), "控制台意外退出") {
		t.Fatalf("未识别控制台退出: %v", err)
	}
	select {
	case <-stopped:
	default:
		t.Error("执行器仍在运行")
	}
}

// stopObserver 记录网关取消后台执行器的时点。
type stopObserver struct{ stopped chan struct{} }

// Serve 收到退出信号后通知测试。
func (worker stopObserver) Serve(ctx context.Context) {
	<-ctx.Done()
	close(worker.stopped)
}

// TestListenerSafety 仅使用测试自身的端口，验证拒绝接管及限时重试。
func TestListenerSafety(t *testing.T) {
	l, err := listenHTTP(t.Context(), "127.0.0.1:0", false)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	addr := l.Addr().String()
	if err := stopLocalListener(t.Context(), "0.0.0.0:8000"); err == nil {
		t.Fatal("不能接管通配地址")
	}
	if _, err := listenHTTP(t.Context(), addr, true); err == nil {
		t.Fatal("不能接管本进程")
	}
	if err := confirmGateway(t.Context(), os.Getpid()); err == nil {
		t.Fatal("测试程序不是网关")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	if _, err := waitForListener(ctx, &net.ListenConfig{}, addr); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("重试没有超时: %v", err)
	}
}

// TestHTTPDiagnostic 核对连接失败分类，并证明原文不进入日志。
func TestHTTPDiagnostic(t *testing.T) {
	var buf bytes.Buffer
	logger := httpErrorLog(logging.New(&buf))
	for input, reason := range map[string]string{
		"http: TLS handshake error":              "tls_handshake_failed",
		"http: Accept error":                     "accept_failed",
		"http: panic serving":                    "connection_panic",
		"http: superfluous response.WriteHeader": "duplicate_response_status",
		"other":                                  "server_transport_error",
	} {
		buf.Reset()
		logger.Println(input, "private-detail")
		if !strings.Contains(buf.String(), reason) || strings.Contains(buf.String(), "private-detail") {
			t.Error(reason)
		}
	}
	for err, want := range map[error]string{
		context.Canceled:         "canceled",
		context.DeadlineExceeded: "timeout",
		syscall.EADDRINUSE:       "address_in_use",
		syscall.EADDRNOTAVAIL:    "address_unavailable",
		os.ErrPermission:         "permission_denied",
	} {
		if listenFailureReason(err) != want {
			t.Error(want)
		}
	}
}
