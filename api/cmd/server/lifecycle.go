// 本文件让后台运行与网关和开发控制台共享启停边界。
package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/sunqirui1987/pi-las/api/service/execution"
)

// serveStack 在监听成功后启动后台；任一前台服务退出就停止接入和领单。
func serveStack(ctx context.Context, server *http.Server, listener net.Listener, runs *execution.Service, frontend func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		runs.Serve(ctx)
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
	select {
	case err = <-finished:
		stopped++
	case <-ctx.Done():
	}
	cancel()
	deadline := time.NewTimer(shutdownTimeout)
	defer deadline.Stop()
	select {
	case <-workerDone:
	case <-deadline.C:
		err = errors.Join(err, errors.New("等待后台执行器退出超时"))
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
