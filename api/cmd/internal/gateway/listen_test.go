// 本文件验证网关监听冲突和本地占用者的识别。
package gateway

import (
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TestListenConflict 验证默认模式返回占用错误，且现有监听仍可建立连接。
func TestListenConflict(t *testing.T) {
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	address := occupied.Addr().String()
	listener, err := listenHTTP(t.Context(), address, false)
	if listener != nil {
		listener.Close()
		t.Fatal("占用端口不能被默认模式接管")
	}
	if !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("预期端口占用错误: %v", err)
	}
	var dialer net.Dialer
	connection, err := dialer.DialContext(t.Context(), "tcp4", address)
	if err != nil {
		t.Fatal(err)
	}
	connection.Close()
}

// TestLocalListenerPID 验证只接受唯一且精确匹配的 PID，不向自身或模糊匹配项发送信号。
func TestLocalListenerPID(t *testing.T) {
	const address = "127.0.0.1:8080"
	pid := os.Getpid() + 1
	process := "p" + strconv.Itoa(pid) + "\x00\n"
	output := process + "f3\x00n" + address + "\x00\n"
	if actual, err := localListenerPID(output, address); err != nil || actual != pid {
		t.Fatalf("精确匹配失败: %v", err)
	}
	for _, invalid := range []string{
		strings.Replace(output, "127.0.0.1", "*", 1),
		strings.Replace(output, strconv.Itoa(pid), strconv.Itoa(os.Getpid()), 1),
		output + "p" + strconv.Itoa(pid+1) + "\x00\n",
	} {
		if _, err := localListenerPID(invalid, address); err == nil {
			t.Fatal("不能接管不符合约束的监听")
		}
	}
}
