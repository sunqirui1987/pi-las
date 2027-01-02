// 本文件以本地解释器替身验证订阅进程的输入、退出原因、事件拒绝和租约失效。
package ros2

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestProcessExit 启动真实子进程但不连接 DDS，确认失去授权时能回收阻塞中的接收器。
func TestProcessExit(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	process := NewProcess("native", 23)
	missing, err := process.Run(t.Context(), "rec", nil, nil, nil)
	if err == nil || missing != "RUNTIME" {
		t.Fatal("未安装运行环境时应报告启动失败")
	}
	const script = `#!/bin/sh
set -eu
test "$ROS_DOMAIN_ID" = "23"
test "$RCUTILS_LOGGING_USE_STDOUT" = "0"
test "$PYTHONSAFEPATH" = "1"
read -r mode
case "$mode" in
    size)
        exit 4
        ;;
    clock)
        exit 5
        ;;
    gap)
        exit 6
        ;;
    fail)
        exit 1
        ;;
    reject|drain)
        echo invalid
        ;;
    wait)
        read -r stop
        ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	lost := errors.New("续租被拒绝")
	invalid := errors.New("事件未通过校验")
	for _, tc := range []struct {
		mode   string
		reason string
		cause  error
	}{
		{"size", "MESSAGE_SIZE", nil},
		{"clock", "SOURCE_CLOCK", nil},
		{"gap", "MESSAGE_GAP", nil},
		{"fail", "RUNTIME", nil},
		{"reject", "REJECTED", invalid},
		{"drain", "REJECTED", invalid},
		{"wait", "INTERRUPTED", lost},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			refreshing := make(chan struct{})
			refresh := func(ctx context.Context) (bool, error) {
				// 让分片错误和续租重叠，模拟数据库在子进程退出时返回取消。
				if tc.mode == "drain" {
					close(refreshing)
					<-ctx.Done()
					return false, ctx.Err()
				}
				// 仅阻塞用例模拟续租失败，其他用例即使跨过首个续租周期也应按进程结果结算。
				if tc.mode == "wait" {
					return false, lost
				}
				return false, nil
			}
			accept := func(_ context.Context, data []byte) error {
				if tc.mode == "drain" {
					select {
					case <-refreshing:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				if string(data) != "invalid" {
					t.Fatal("子进程输出与事件不符")
				}
				return invalid
			}
			reason, err := process.Run(ctx, "rec", []byte(tc.mode), refresh, accept)
			if err == nil || reason != tc.reason || tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatalf("退出原因 %s，错误 %v", reason, err)
			}
		})
	}
}

// TestReadEventsDrainsDuringUpload 模拟云端写入阻塞，订阅进程仍能写完后续分片与停止事件。
func TestReadEventsDrainsDuringUpload(t *testing.T) {
	out, writer := io.Pipe()
	defer out.Close()
	written := make(chan struct{})
	go func() {
		defer writer.Close()
		for _, event := range []string{"first", "second", "finish"} {
			if _, err := io.WriteString(writer, event+"\n"); err != nil {
				return
			}
		}
		close(written)
	}()
	var got []string
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	err := readEvents(ctx, out, func(ctx context.Context, data []byte) error {
		select {
		case <-written:
		case <-ctx.Done():
			return ctx.Err()
		}
		got = append(got, string(data))
		return nil
	})
	if err != nil || strings.Join(got, ",") != "first,second,finish" {
		t.Fatalf("事件顺序 %v，错误 %v", got, err)
	}
}

// TestReadEventsBacklog 缓冲用尽后立即取消阻塞中的写入，绝不提交尾部清单。
func TestReadEventsBacklog(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	out := io.NopCloser(strings.NewReader(strings.Repeat("part\n", 140) + "finish\n"))
	err := readEvents(ctx, out, func(ctx context.Context, data []byte) error {
		if string(data) == "finish" {
			t.Fatal("超限后提交了结束事件")
		}
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, errBacklog) {
		t.Fatalf("缓冲超限未中止: %v", err)
	}
}
