// 本文件用模拟 ROS 容器和内存对象存储验证后台订阅、终止与封存的真实数据库检查点。
package router_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/service/capture"
	"github.com/sunqirui1987/pi-las/api/service/capture/ros2"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestReceiverProcess 验证正常停止时仍接收尾片，其他退出路径均不可发布残缺录制。
func TestReceiverProcess(t *testing.T) {
	bin := t.TempDir()
	script, err := os.ReadFile("testdata/receiver.py")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "docker"), script, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	db := newMemberTestDatabase(t)
	bucket := newManagedBucket(newEpisodeStorage(t))
	routes := assembleTestRoutes(t, db, bucket)
	database := store.NewDatabase(db)
	repo := store.NewCaptureRepository(database)
	service := capture.NewService(repo, bucket, store.NewClientTokenRepository(database), 37)
	receiver := capture.NewReceiver(repo, service, database, ros2.NewProcess("docker", 37))
	const plan = `{"name":"%s","device":"sensor","seconds":30,"streams":[{"topic":"/temperature","message_type":"std_msgs/msg/Float32","hz":1}]}`
	ids := make(map[string]string)
	for _, name := range []string{"drain", "empty", "early", "invalid"} {
		res := call(routes, "POST", capturesPath+"/ros2", consoleToken, consoleOrigin, name, fmt.Sprintf(plan, name))
		ids[name] = workflowResponse[capture.Summary](t, res, 202).ID
	}

	// 等待进程退出后才清理临时数据库与 PATH，避免后台线程触碰后续用例。
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		receiver.Serve(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	failures := map[string]string{"empty": "EMPTY_TOPIC", "early": "INTERRUPTED", "invalid": "REJECTED"}
	path := capturesPath + "/" + ids["drain"]
	stopping := false
	sealed := false
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for !sealed || len(failures) != 0 {
		select {
		case <-ctx.Done():
			t.Fatalf("订阅结算超时，封存=%v，待确认=%v", sealed, failures)
		case <-ticker.C:
		}
		res := call(routes, "GET", capturesPath, consoleToken, "", "", "")
		for _, item := range workflowResponse[[]capture.Summary](t, res, 200) {
			if item.ID != ids[item.Name] {
				t.Fatal("订阅计划与录制编号不一致")
			}
			if item.State == "FAILED" {
				if item.Name == "drain" || item.Format != "" {
					t.Fatalf("意外的订阅失败或发布了残缺录制，原因 %s", item.Failure)
				}
				if want, ok := failures[item.Name]; ok && item.Failure != want {
					t.Fatalf("%s 退出原因 %s，应为 %s", item.Name, item.Failure, want)
				}
				delete(failures, item.Name)
			}
			if item.State == "RECEIVING" && item.Name == "drain" && !stopping {
				requireStatus(t, call(routes, "POST", path+"/receiver", consoleToken, consoleOrigin, "stop", `{"action":"stop"}`), 200)
				stopping = true
			}
			if item.State == "SEALED" {
				if item.Name != "drain" || !stopping || item.Parts != 1 || item.Format != "LEROBOT_V3" {
					t.Fatal("录制在停止前或缺少尾片时封存")
				}
				sealed = true
			}
		}
	}
	response := call(routes, "GET", path+"/download", consoleToken, "", "", "")
	requireStatus(t, response, 200)
	data := captureArchive(t, response)[framePath]
	frames, err := parquet.Read[struct {
		Value float32 `parquet:"observation.state"`
	}](bytes.NewReader(data), int64(len(data)))
	if err != nil || len(frames) != 1 || frames[0].Value != 10 {
		t.Fatal("封存后的轨迹没有保留停止前接收的温度样本")
	}
}
