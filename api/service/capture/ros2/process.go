// Package ros2 启动固定的 ROS 2 只读订阅程序。计划走管道，不拼接命令，不传平台凭证。
package ros2

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"time"
)

//go:embed receiver.py
var program string

// Process 在部署时固定解释器环境和域。标准错误可能含设备数据，不转发给日志。
type Process struct {
	runtime string
	domain  string
}

// NewProcess 只保存配置，实际进程由网关成功领取计划后启动。
func NewProcess(runtime string, domainID int) *Process {
	return &Process{runtime: runtime, domain: strconv.Itoa(domainID)}
}

// command 容器模式只使用预置镜像。主机模式继承部署时加载的 ROS 运行环境。
func (p *Process) command(ctx context.Context, id string) *exec.Cmd {
	domain := "ROS_DOMAIN_ID=" + p.domain
	if p.runtime == "docker" {
		return exec.CommandContext(ctx, "docker", "run", "--pull=never", "--rm", "-i",
			"--name", "pilas-ros-"+id, "--network", "host", "--cap-drop", "ALL",
			"--security-opt", "no-new-privileges", "--user", "65534:65534", "--read-only",
			"--tmpfs", "/tmp:rw,nosuid,size=64m", "--pids-limit", "128", "--memory", "512m",
			"-e", "HOME=/tmp", "-e", domain, "-e", "FASTDDS_BUILTIN_TRANSPORTS=UDPv4",
			"ros:jazzy-ros-core", "python3", "-u", "-c", program)
	}
	cmd := exec.CommandContext(ctx, "python3", "-u", "-c", program)
	cmd.Env = append(os.Environ(), domain, "RCUTILS_LOGGING_USE_STDOUT=0", "PYTHONSAFEPATH=1")
	return cmd
}

// Run 持续读取订阅事件，按原顺序交给网关确认，独立续租可在没有消息时通知子进程排空退出。
func (p *Process) Run(ctx context.Context, id string, plan []byte, refresh func(context.Context) (bool, error), accept func(context.Context, []byte) error) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := p.command(ctx, id)
	input, err := cmd.StdinPipe()
	if err != nil {
		return "PIPE", err
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		return "PIPE", err
	}
	defer output.Close()
	if err := cmd.Start(); err != nil {
		return "RUNTIME", err
	}
	if _, err := input.Write(append(plan, '\n')); err != nil {
		cancel()
		return "PIPE", errors.Join(err, cmd.Wait())
	}
	done := make(chan error, 1)
	go func() {
		err := monitor(ctx, input, refresh)
		if err != nil {
			cancel()
		}
		done <- err
	}()
	readErr := readEvents(ctx, output, accept)
	if readErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	cancel()
	if err := <-done; err != nil {
		return "INTERRUPTED", err
	}
	if errors.Is(readErr, errBacklog) {
		return "RECEIVER_BACKLOG", readErr
	}
	if readErr != nil {
		return "REJECTED", readErr
	}
	var exit *exec.ExitError
	if errors.As(waitErr, &exit) {
		switch exit.ExitCode() {
		case 3:
			return "EMPTY_TOPIC", waitErr
		case 4:
			return "MESSAGE_SIZE", waitErr
		case 5:
			return "SOURCE_CLOCK", waitErr
		case 6:
			return "MESSAGE_GAP", waitErr
		}
	}
	if waitErr != nil {
		return "RUNTIME", waitErr
	}
	return "", nil
}

// monitor 每秒检查成员授权和停止意图，关闭输入管道意味着立即停止并提交尾片。
func monitor(ctx context.Context, input io.WriteCloser, refresh func(context.Context) (bool, error)) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			stop, err := refresh(ctx)
			// 读片失败或进程已退出会取消在途续租。收尾引发的取消不能覆盖原始退出原因。
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				return err
			}
			// 关闭输入只发送一次停止意图，生成文件期间仍需续租。
			if stop && input != nil {
				if err := input.Close(); err != nil {
					return err
				}
				input = nil
			}
		}
	}
}

var errBacklog = errors.New("ROS 2 接收缓冲已满")

// readEvents 把管道读取与云端存储分开。分片仍逐条提交，finish 不能越过在途写入。
// 每个接收器限制事件数和总字节，超限即中止，避免订阅阻塞后把截断的数据封存为成功。
func readEvents(ctx context.Context, output io.ReadCloser, accept func(context.Context, []byte) error) error {
	ctx, abort := context.WithCancelCause(ctx)
	defer abort(nil)
	events := make(chan []byte, 128)
	var pending atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(events)
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 65536), 16<<20)
		for scanner.Scan() {
			data := scanner.Bytes()
			if pending.Add(int64(len(data))) > 32<<20 {
				abort(errBacklog)
				return
			}
			select {
			case events <- bytes.Clone(data):
			default:
				abort(errBacklog)
				return
			}
		}
		if err := scanner.Err(); err != nil {
			abort(err)
		}
	}()
	for data := range events {
		if ctx.Err() != nil {
			break
		}
		if err := accept(ctx, data); err != nil {
			abort(err)
			// 读取端可能仍在等待下一行。关闭管道后等它结束，再由 Run 回收进程。
			output.Close()
			break
		}
		pending.Add(-int64(len(data)))
	}
	<-done
	return context.Cause(ctx)
}
