//go:build sdkcheck

// 本文件验证设备示教与隔离 ROS 2 录制通过同一发布服务和已安装的训练 SDK 交付。
package router_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/capture"
	"github.com/sunqirui1987/pi-las/api/service/capture/ros2"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	"github.com/sunqirui1987/pi-las/api/service/training"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
)

// compressedCDR 生成仅用于测试的 16×16 灰度压缩图像，包含 CDR1 封装头与空坐标系。
func compressedCDR(t *testing.T, value byte) string {
	t.Helper()
	picture := image.NewGray(image.Rect(0, 0, 16, 16))
	picture.Pix = bytes.Repeat([]byte{value}, 256)
	var buf bytes.Buffer
	if err := png.Encode(&buf, picture); err != nil {
		t.Fatal(err)
	}
	header := make([]byte, 20)
	header[1] = 1
	header[12] = 1
	header = binary.LittleEndian.AppendUint32(header, 4)
	header = append(header, 'p', 'n', 'g', 0)
	header = binary.LittleEndian.AppendUint32(header, uint32(buf.Len()))
	return base64.StdEncoding.EncodeToString(append(header, buf.Bytes()...))
}

// TestCaptureTrainingSDK 运行发布给设备的实际示教脚本及正式接口。
func TestCaptureTrainingSDK(t *testing.T) {
	db := newMemberTestDatabase(t)
	bucket := newManagedBucket(newEpisodeStorage(t))
	routes, pool := workflowFixture(t, db, bucket)
	server := httptest.NewServer(routes)
	defer server.Close()
	var rows strings.Builder
	for i := range 10 {
		front := compressedCDR(t, byte(32+12*i))
		wrist := compressedCDR(t, byte(216-12*i))
		fmt.Fprintf(&rows, `{"t_ns":"%d","front":%q,"wrist":%q,"joints":[%d,2,3,4,5,90],"target":[1,2,3,4,5,%d]}`+"\n", i*100000000, front, wrist, i, 10+i)
	}
	// 两次独立录制共用同样的两路视频，第二次不能增加媒体对象。
	for _, key := range []string{"create", "repeat"} {
		item := workflowResponse[capture.Summary](t, call(routes, "POST", capturesPath, consoleToken, consoleOrigin, key, `{"name":"独立录制名","api_key_id":"client"}`), 201)
		cmd := exec.CommandContext(t.Context(), "python", "../../frontend/public/samples/upload_demonstration.py", "闭合夹爪", "10")
		cmd.Env = append(os.Environ(), "PILAS_BASE_URL="+server.URL, "PILAS_API_KEY="+publicToken, "PILAS_RECORDING_ID="+item.ID)
		cmd.Stdin = strings.NewReader(rows.String())
		if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "SEALED" {
			t.Fatalf("设备示例未封存 %v %s", err, out)
		}
		if key == "create" {
			verifyCapturePublication(t, routes, pool, item.ID)
		}
		videos := 0
		for path, data := range bucket.files {
			if strings.HasSuffix(path, ".mp4") {
				if path != storage.VideoKey(domain.WorkspaceID, data) {
					t.Fatal("视频没有按工作台和内容复用")
				}
				videos++
			} else if !strings.HasPrefix(path, "input/record/") && !strings.HasPrefix(path, "output/train/") && !strings.HasPrefix(path, "output/workflow/") {
				t.Fatal("对象超出约定的存储目录")
			}
		}
		if videos != 2 {
			t.Fatalf("两路视频应始终只有两个对象，实际 %d", videos)
		}
	}
}

// TestROSTrainingSDK 在无网络的 Jazzy 容器中执行实际 DDS 回调，隔离所有模拟控制话题。
func TestROSTrainingSDK(t *testing.T) {
	bin := t.TempDir()
	base, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	// 替代测试进程的本机解释器入口，容器内仍执行仓库中相同的接收和封片程序。
	const script = `#!/bin/sh
exec docker run --rm -i --pull=never --network none -v "$FIXTURE:/tmp/ros_training.py:ro" -v "$RECEIVER:/tmp/receiver.py:ro" ros:jazzy-ros-core python3 /tmp/ros_training.py
`
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FIXTURE", filepath.Join(base, "testdata/ros_training.py"))
	t.Setenv("RECEIVER", filepath.Join(base, "../service/capture/ros2/receiver.py"))
	db := newMemberTestDatabase(t)
	bucket := newManagedBucket(newEpisodeStorage(t))
	routes, pool := workflowFixture(t, db, bucket)
	database := store.NewDatabase(db)
	repo := store.NewCaptureRepository(database)
	service := capture.NewService(repo, bucket, store.NewClientTokenRepository(database), 37)
	receiver := capture.NewReceiver(repo, service, database, ros2.NewProcess("native", 37))
	const launch = `{"name":"独立录制名","task":"闭合夹爪","device":"robot01","seconds":3,"streams":[
 {"key":"wrist","topic":"/fixture/wrist","message_type":"sensor_msgs/msg/Image","hz":10},
 {"key":"target","topic":"/fixture/target","message_type":"sensor_msgs/msg/JointState","action":true,"hz":10},
 {"key":"front","topic":"/fixture/front","message_type":"sensor_msgs/msg/Image","hz":10},
 {"key":"joints","topic":"/fixture/state","message_type":"sensor_msgs/msg/JointState","hz":10}]}`
	item := workflowResponse[capture.Summary](t, call(routes, "POST", capturesPath+"/ros2", consoleToken, consoleOrigin, "launch", launch), 202)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		receiver.Serve(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("ROS 2 接收超时")
		case <-ticker.C:
		}
		rows := workflowResponse[[]capture.Summary](t, call(routes, "GET", capturesPath, consoleToken, "", "", ""), 200)
		if rows[0].State == "FAILED" {
			t.Fatalf("ROS 2 录制失败 %s", rows[0].Failure)
		}
		if rows[0].State == "SEALED" {
			break
		}
	}
	verifyCapturePublication(t, routes, pool, item.ID)
}

// verifyCapturePublication 登记后使用正式预检、发布、授权和 SDK，禁止绕过发布直接读归档。
func verifyCapturePublication(t *testing.T, routes http.Handler, pool *taskqueue.Pool, id string) {
	t.Helper()
	reg := workflowResponse[struct {
		ID string `json:"dataset_id"`
	}](t, call(routes, "POST", capturesPath+"/"+id+"/register", consoleToken, consoleOrigin, "register", `{"name":"双机位示范"}`), 201)
	flow := saveFixtureWorkflow(t, routes)
	path := consoleWorkflows + "/" + flow.ID
	job := flowrun.Request{Revision: flow.Revision, DatasetID: reg.ID}
	check := call(routes, "POST", path+"/preflight", consoleToken, consoleOrigin, "", testDatasetJSON(t, job))
	job.Basis = workflowResponse[flowrun.Preflight](t, check, 200).Basis
	runs := path + "/runs"
	run := call(routes, "POST", runs, consoleToken, consoleOrigin, "capture-workflow", testDatasetJSON(t, job))
	queued := workflowResponse[flowrun.View](t, run, 202)
	result := finishCacheRun(t, t.Context(), routes, pool, runs, queued.ID)
	if result.ResultID == "" {
		t.Fatal("采集数据未生成工作流结果")
	}
	raw := publishCapturePlan(t, routes, "raw", reg.ID)
	labeled := publishCapturePlan(t, routes, "labeled", result.ResultID)
	sample := resultPreview(t, routes, reg.ID).Samples[0]
	text := `{"task_description":"闭合夹爪","segments":[{"start":0.1,"end":0.3,"skill":"Reach","description":"靠近","subtask":"靠近方块"},{"start":0.3,"end":0.5,"skill":"Pick","description":"夹取","subtask":"夹住方块"}]}`
	review := dataset.Review{
		Name: "子任务",
		Changes: []dataset.Correction{{
			Episode:  sample.Episode.Index,
			Revision: "stale",
			ID:       "manual/actions",
			Text:     &text,
		}},
	}
	reviews := consoleDatasets + "/" + reg.ID + "/reviews"
	requireStatus(t, call(routes, "POST", reviews, consoleToken, consoleOrigin, "stale", testDatasetJSON(t, review)), 409)
	review.Changes[0].Revision = sample.Revision
	saved := workflowResponse[struct {
		ID string `json:"dataset_id"`
	}](t, call(routes, "POST", reviews, consoleToken, consoleOrigin, "manual", testDatasetJSON(t, review)), 201)
	merged := publishCapturePlan(t, routes, "merged", reg.ID, result.ResultID, saved.ID)
	server := httptest.NewServer(routes)
	defer server.Close()
	home := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "python", "testdata/verify_capture.py")
	cmd.Env = append(os.Environ(),
		"PILAS_BASE_URL="+server.URL,
		"PILAS_API_KEY="+publicToken,
		"PILAS_PLAN="+raw,
		"PILAS_WORKFLOW_PLAN="+labeled,
		"PILAS_MERGED_PLAN="+merged,
		"HOME="+home,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("发布读回失败 %v %s", err, out)
	}
	checkPublication(t, filepath.Join(home, "export"), "--subtasks")
}

// publishCapturePlan 按同一录制的不同来源发布独立版本，合并时只保留一条示范。
func publishCapturePlan(t *testing.T, routes http.Handler, key string, ids ...string) string {
	t.Helper()
	input := training.Request{Template: "python", Horizon: 2, IDs: ids, Merge: len(ids) > 1}
	preview := workflowResponse[training.Plan](t, call(routes, "POST", "/internal/training/preview", consoleToken, consoleOrigin, "", testDatasetJSON(t, input)), 200)
	if len(preview.Issues) != 0 {
		t.Fatalf("通用预检失败 %v", preview.Issues)
	}
	for _, source := range preview.Sources {
		if len(source.ExportIssues) > 0 {
			t.Fatalf("实际可导出的示范被误报 %v", source.ExportIssues)
		}
	}
	input.Revision = preview.Revision
	const path = "/internal/training/plans"
	plan := workflowResponse[training.Plan](t, call(routes, "POST", path, consoleToken, consoleOrigin, "plan-"+key, testDatasetJSON(t, input)), 201)
	requireStatus(t, call(routes, "POST", path+"/"+plan.ID+"/key", consoleToken, consoleOrigin, "issue-"+key, `{"api_key_id":"client"}`), 200)
	if plan.Quality.Total != 1 || plan.Quality.Removed != len(ids)-1 {
		t.Fatal("同一录制被重复计入发布版本")
	}
	if key == "merged" && plan.Quality.SubtaskFrames != plan.Quality.Frames-1 {
		t.Fatal("合并后子任务覆盖帧数错误")
	}
	return plan.ID
}
