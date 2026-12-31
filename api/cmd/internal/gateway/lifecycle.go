// 本文件让后台运行与网关和开发控制台共享启停边界。
package gateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// backgroundWorker 停止领单并在退出前结算自身处理的任务。
type backgroundWorker interface {
	// Serve 运行后台循环，直到收到停止信号。
	Serve(context.Context)
}

// serveStack 在监听成功后启动后台；任一前台服务退出就停止接入和领单。
func serveStack(ctx context.Context, server *http.Server, listener net.Listener, worker backgroundWorker, frontend func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Serve(ctx)
	}()
	finished := make(chan error, 2)
	go func() {
		finished <- serve(ctx, server, listener)
	}()
	if frontend != nil {
		go func() {
			finished <- frontend(ctx)
		}()
	}
	var err error
	stopped := 0
	reason := "shutdown_signal"
	select {
	case err = <-finished:
		stopped++
		reason = "service_exited"
	case <-ctx.Done():
	}
	logging.FromContext(ctx).InfoContext(ctx, "gateway.stopping", "reason", reason)
	cancel()
	deadline := time.NewTimer(operatortask.DrainTimeout)
	defer deadline.Stop()
	select {
	case <-workerDone:
	case <-deadline.C:
		err = errors.Join(err, gatewayFailure(context.DeadlineExceeded, "shutdown_worker", "timeout", ""))
	}
	services := 1
	if frontend != nil {
		services++
	}
	for stopped < services {
		err = errors.Join(err, <-finished)
		stopped++
	}
	return err
}

// serve 停止接入并限时等待在途请求，超时则关闭连接。
func serve(ctx context.Context, server *http.Server, listener net.Listener) error {
	if ctx.Err() != nil {
		return gatewayFailure(listener.Close(), "close_listener", "close_failed", "")
	}
	logger := logging.FromContext(ctx)
	logger.InfoContext(ctx, "gateway.http_listening")
	finished := make(chan error, 1)
	go func() {
		finished <- server.Serve(listener)
	}()
	select {
	case err := <-finished:
		return gatewayFailure(err, "serve_http", "serve_failed", "")
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		err := server.Shutdown(shutdown)
		if err != nil {
			err = errors.Join(err, server.Close())
		}
		listenErr := <-finished
		if !errors.Is(listenErr, http.ErrServerClosed) {
			err = errors.Join(err, listenErr)
		}
		return gatewayFailure(err, "shutdown_http", listenFailureReason(err), "")
	}
}

// workerGroup 让任务执行与 ROS 接收复用网关的退出时限。
type workerGroup []backgroundWorker

// Serve 仅在所有后台循环都已释放资源后返回。
func (workers workerGroup) Serve(ctx context.Context) {
	var group sync.WaitGroup
	for _, worker := range workers {
		group.Go(func() {
			worker.Serve(ctx)
		})
	}
	group.Wait()
}
