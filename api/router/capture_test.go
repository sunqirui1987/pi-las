// 本文件验证真实采集路由与 PostgreSQL 检查点，云目录使用显式内存夹具。
package router_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/capture"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
)

const devicePath = "/v1/captures/"
const capturesPath = "/internal/captures"
const beginForce = `{"op":"begin","capture_id":"trial-008","task":"夹爪测力","clock":"collector_monotonic","streams":[{"key":"grip_force","kind":"force","encoding":"jsonl","fields":[{"name":"force","unit":"N","dtype":"float32"}],"hz":1,"required":true}]}`
const finishForce = `{"op":"finish","capture_id":"trial-008","duration_ns":"2000000000","streams":[{"key":"grip_force","parts":2,"samples":2}],"gaps":[]}`
const queryForce = `{"op":"status","capture_id":"trial-008"}`

// forcePart 构造带有真实原始字节摘要的一秒测力分片。
func forcePart(seq, value int) string {
	row := fmt.Sprintf("{\"t_ns\":\"%d\",\"values\":[%d]}\n", seq*1000000000, value)
	return fmt.Sprintf(`{"op":"part","capture_id":"trial-008","key":"grip_force","seq":%d,"start_ns":"%d","end_ns":"%d","samples":1,"sha256":"%s","jsonl":%q}`, seq, seq*1000000000, (seq+1)*1000000000, digest(row), row)
}

// TestCaptureRecovery 核对鉴权、缺片恢复、并发重放、原件下载与共享数据集引用。
func TestCaptureRecovery(t *testing.T) {
	db := newMemberTestDatabase(t)
	bucket := newManagedBucket(newEpisodeStorage(t))
	routes := assembleTestRoutes(t, db, bucket)
	token := publicToken
	form := `{"name":"测试采集","api_key_id":"client"}`
	requireStatus(t, call(routes, "POST", capturesPath, consoleToken, "https://other.test", "create", form), 403)
	create := call(routes, "POST", capturesPath, consoleToken, consoleOrigin, "create", form)
	requireStatus(t, create, 201)
	var item capture.Summary
	if json.Unmarshal(create.Body.Bytes(), &item) != nil || item.ID == "" || strings.Contains(create.Body.String(), token) {
		t.Fatal("创建响应未隔离授权")
	}
	path := capturesPath + "/" + item.ID
	send := func(key, body string) *httptest.ResponseRecorder {
		return call(routes, "POST", devicePath+item.ID, token, "", key, body)
	}
	for _, bad := range []string{consoleToken, otherToken, "", token + "1"} {
		requireStatus(t, call(routes, "POST", devicePath+item.ID, bad, consoleOrigin, "bad", beginForce), 401)
	}
	// 同一反馈话题不能靠改通道名同时充当动作监督。
	const duplicateTopic = `{"op":"begin","capture_id":"trial-008","task":"抓取","clock":"dds_source","streams":[
		{"key":"joints","kind":"state","encoding":"cdr","message_type":"sensor_msgs/msg/JointState","topic":"/joint_states","hz":10,"required":true},
		{"key":"target","kind":"action","encoding":"cdr","message_type":"sensor_msgs/msg/JointState","topic":"/joint_states","hz":10,"required":true}
	]}`
	requireStatus(t, send("duplicate-topic", duplicateTopic), 400)
	requireStatus(t, send("", beginForce), 400)
	requireStatus(t, send("begin", beginForce), 201)
	requireStatus(t, send("begin", strings.Replace(beginForce, "夹爪测力", "异参", 1)), 409)
	requireStatus(t, send("bad", strings.Replace(forcePart(0, 2), "sha256\":\"", "sha256\":\"0", 1)), 422)
	requireStatus(t, send("one", forcePart(1, 3)), 200)
	second := fixtureClientJWT("next")
	keyRow := entity.ClientToken{ExpiresAt: time.Now().Add(time.Hour), ID: "next", WorkspaceID: "workspace", Name: "备用设备", Digest: digest(second)}
	if err := db.WithContext(t.Context()).Create(&keyRow).Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(t, call(routes, "POST", devicePath+item.ID, second, "", "", queryForce), 404)
	requireStatus(t, call(routes, "POST", path+"/key", consoleToken, consoleOrigin, "missing", `{"api_key_id":"other"}`), 400)
	requireStatus(t, call(routes, "POST", path+"/key", consoleToken, consoleOrigin, "replace", `{"api_key_id":"next"}`), 200)
	requireStatus(t, send("one", forcePart(1, 3)), 404)
	token = second
	requireStatus(t, send("finish", finishForce), 409)
	routes = assembleTestRoutes(t, db, bucket)
	status := send("", queryForce)
	requireStatus(t, status, 200)
	if !strings.Contains(status.Body.String(), `"confirmed_ranges":[[1,2]]`) {
		t.Fatal("重启后未恢复已确认片号")
	}
	for _, response := range parallelCalls(5, func(i int) *httptest.ResponseRecorder {
		return send(fmt.Sprintf("zero-%d", i%2), forcePart(0, 2))
	}) {
		requireStatus(t, response, 200)
	}
	requireStatus(t, send("other", forcePart(0, 5)), 409)
	for _, response := range parallelCalls(3, func(i int) *httptest.ResponseRecorder {
		return send("finish", finishForce)
	}) {
		reply := workflowResponse[capture.Reply](t, response, 200)
		if reply.Format != "LEROBOT_V3" || reply.State != "SEALED" {
			t.Fatal("封存回执缺少数据集格式")
		}
	}
	requireStatus(t, call(routes, "POST", path+"/key", consoleToken, consoleOrigin, "late", `{"api_key_id":"client"}`), 404)
	requireStatus(t, send("late", forcePart(2, 7)), 409)
	raw := call(routes, "GET", path+"/download", consoleToken, "", "", "")
	requireStatus(t, raw, 200)
	files := captureArchive(t, raw)
	frames, err := parquet.Read[struct {
		State     float32 `parquet:"observation.state"`
		Timestamp float32 `parquet:"timestamp"`
	}](bytes.NewReader(files[framePath]), int64(len(files[framePath])))
	if err != nil || len(frames) != 2 || frames[0].State != 2 || frames[1].State != 3 || frames[1].Timestamp != 1 || bytes.Contains(files["meta/info.json"], []byte(`"action"`)) {
		t.Fatal("数值轨迹错误或伪造了动作")
	}
	reg := call(routes, "POST", path+"/register", consoleToken, consoleOrigin, "register", `{"name":"力值"}`)
	requireStatus(t, reg, 201)
	var result struct {
		ID string `json:"dataset_id"`
	}
	if json.Unmarshal(reg.Body.Bytes(), &result) != nil || result.ID == "" {
		t.Fatal("登记未返回数据集编号")
	}
	requireStatus(t, call(routes, "DELETE", path, consoleToken, consoleOrigin, "remove", ""), 409)
	requireStatus(t, call(routes, "GET", consoleDatasets+"/"+result.ID+"/download", consoleToken, "", "", ""), 200)
	// 权限以当前共享登记为准，不能用任何私人录制编号绕过。
	root := consoleDatasets + "/" + result.ID
	partURL := root + "/recording/grip_force/1"
	for _, url := range []string{root + "/preview", root + "/download"} {
		requireStatus(t, call(routes, "GET", url, publicToken, "", "", ""), 401)
		requireStatus(t, call(routes, "GET", strings.Replace(url, result.ID, item.ID, 1), consoleToken, "", "", ""), 404)
	}
	other := workflowOtherMember(t, db)
	index := workflowResponse[dataset.Preview](t, accountCall(routes, "GET", root+"/preview", other, "", ""), 200)
	if len(index.Samples) != 1 || index.Format != "LEROBOT_V3" || index.Samples[0].Episode.TrajectoryWindow == 0 {
		t.Fatal("应仅返回 LeRobot Episode 索引")
	}
	detail := workflowResponse[dataset.Dataset](t, accountCall(routes, "GET", root, other, "", ""), 200)
	if detail.PreviewKind != "episodes" {
		t.Fatal("设备采集应展示 Episode 播放器")
	}
	trajectoryURL := root + "/preview/trajectory?episode=0&input_revision=" + index.Samples[0].Revision + "&start="
	requireStatus(t, call(routes, "GET", trajectoryURL+"0", publicToken, "", "", ""), 401)
	requireStatus(t, accountCall(routes, "GET", trajectoryURL+"2", other, "", ""), 400)
	stale := strings.Replace(trajectoryURL, index.Samples[0].Revision, strings.Repeat("0", 64), 1)
	requireStatus(t, accountCall(routes, "GET", stale+"0", other, "", ""), 409)
	page := accountCall(routes, "GET", trajectoryURL+"1", other, "", "")
	trace := workflowResponse[dataset.Trajectory](t, page, 200)
	if trace.FirstIndex != 1 || !reflect.DeepEqual(trace.TaskIndices, []int64{0}) || trace.Tasks[0] == "" {
		t.Fatal("窗口没有按原始帧号解析总任务")
	}
	if page.Header().Get("Cache-Control") != "no-store" || len(trace.Features) != 1 || len(trace.Timestamps) != 1 || trace.Timestamps[0] != 1 || trace.Features[0].Values[0][0] != 3 {
		t.Fatal("单轴测力轨迹与 Parquet 帧不一致")
	}
	// 成员只能读取已封存的文件，控制台不提供上传分片的读取入口。
	requireStatus(t, accountCall(routes, "GET", partURL, other, "", ""), 404)
	var part entity.CapturePart
	if err := db.WithContext(t.Context()).Where("workspace_id = ? AND recording_id = ? AND seq = ?", "workspace", item.ID, 1).Take(&part).Error; err != nil {
		t.Fatal(err)
	}
	bucket.files[part.ObjectKey] = []byte("{}")
	// 原始传输片损坏不会改变已生成的轨迹。
	requireStatus(t, accountCall(routes, "GET", trajectoryURL+"0", other, "", ""), 200)
	var file entity.CaptureFile
	if err := db.WithContext(t.Context()).Where("workspace_id = ? AND recording_id = ? AND path = ?", "workspace", item.ID, framePath).Take(&file).Error; err != nil {
		t.Fatal(err)
	}
	bucket.files[file.ObjectKey] = make([]byte, file.Size)
	preview := workflowResponse[dataset.Preview](t, accountCall(routes, "GET", root+"/preview", other, "", ""), 200)
	corrupted := strings.Replace(trajectoryURL, index.Samples[0].Revision, preview.Samples[0].Revision, 1)
	requireStatus(t, accountCall(routes, "GET", corrupted+"0", other, "", ""), 409)
	requireStatus(t, call(routes, "DELETE", consoleDatasets+"/"+result.ID, consoleToken, consoleOrigin, "delete-dataset", ""), 200)
	requireStatus(t, call(routes, "GET", root+"/download", consoleToken, "", "", ""), 404)
	requireStatus(t, accountCall(routes, "GET", trajectoryURL+"0", other, "", ""), 404)
	requireStatus(t, call(routes, "DELETE", path, consoleToken, consoleOrigin, "remove", ""), 200)
	requireStatus(t, send("", queryForce), 404)
}

// TestCaptureOwner 在登录成员切换、禁用和授权失效后复核身份。
func TestCaptureOwner(t *testing.T) {
	db := newMemberTestDatabase(t).WithContext(t.Context())
	routes := assembleTestRoutes(t, db, newEpisodeStorage(t))
	token := publicToken
	keyID := "client"
	row := entity.Capture{ID: "private", Name: "私有录制", WorkspaceID: "workspace", Owner: "beta", APIKeyID: &keyID, State: "WAITING", ExpiresAt: time.Now().Add(time.Hour)}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal("无法准备授权")
	}
	requireStatus(t, call(routes, "DELETE", capturesPath+"/private", consoleToken, consoleOrigin, "remove", ""), 404)
	requireStatus(t, call(routes, "POST", devicePath+row.ID, token, "", "begin", beginForce), 201)
	requireStatus(t, call(routes, "POST", devicePath+row.ID, token, "", "abort", `{"op":"abort","capture_id":"trial-008","reason":"OPERATOR_CANCELLED"}`), 200)
	requireStatus(t, call(routes, "POST", devicePath+row.ID, token, "", "finish", finishForce), 409)
	if result := db.Model(&entity.User{}).Where("id = ?", "beta").Update("disabled", true); result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("停用失败")
	}
	requireStatus(t, call(routes, "POST", devicePath+row.ID, token, "", "begin", beginForce), 404)
}

// TestNativeContainers 按云端容器原格式登记，不伪造 Episode 数量。
func TestNativeContainers(t *testing.T) {
	db := newMemberTestDatabase(t)
	fixture := &deliveryBucket{
		datasetStorage: newEpisodeStorage(t),
		root:           storage.Location{ConnectionID: "delivery", Bucket: "outputs", Prefix: "reviewed/"},
		files:          make(map[string][]byte),
	}
	routes, _ := workflowFixture(t, db, fixture)
	workflowRecording(t, db, routes)
	flow := saveFixtureWorkflow(t, routes)
	flow.Graph = graph.Canvas{Edges: []graph.Edge{{From: graph.InputNode, To: graph.OutputNode}}}
	flow = updateCacheGraph(t, routes, flow)
	for _, ext := range []string{"mcap", "h5", "db3", "bag"} {
		prefix := "raw/" + ext + "/"
		key := prefix + "one." + ext
		path := "one." + ext
		if ext == "db3" {
			path = "sample/sample.db3"
			key = prefix + "sample.db3"
			manifest, err := os.ReadFile("../service/dataset/internal/formats/testdata/sample/metadata.yaml")
			if err != nil {
				t.Fatal(err)
			}
			meta := prefix + "metadata.yaml"
			fixture.objects = append(fixture.objects, storage.Object{
				Key: meta, Hash: digest(string(manifest)), Size: int64(len(manifest)), PutTime: 1,
			})
			fixture.bodies[meta] = manifest
		}
		data, err := os.ReadFile("../service/dataset/internal/formats/testdata/" + path)
		if err != nil {
			t.Fatal(err)
		}
		fixture.objects = append(fixture.objects, storage.Object{Key: key, Hash: digest(string(data)), Size: int64(len(data)), PutTime: 1})
		fixture.bodies[key] = data
		if ext == "mcap" {
			meta := prefix + "metadata.yaml"
			text := "rosbag2_bagfile_information:\n  storage_identifier: mcap\n  relative_file_paths: [one.mcap]\n  starting_time: {nanoseconds_since_epoch: 1704067200000000000}\n  duration: {nanoseconds: 4500000000}\n"
			fixture.objects = append(fixture.objects, storage.Object{Key: meta, Hash: digest(text), Size: int64(len(text)), PutTime: 1})
			fixture.bodies[meta] = []byte(text)
		}
		loc := `{"connection_id":"test","bucket":"bucket","prefix":"` + prefix + `"}`
		check := call(routes, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", `{"location":`+loc+`}`)
		requireStatus(t, check, 200)
		var info struct {
			Detail   string `json:"detail"`
			Format   string `json:"format"`
			Revision string `json:"input_revision"`
		}
		if json.Unmarshal(check.Body.Bytes(), &info) != nil || info.Detail == "" || info.Format == "" || info.Format == "LEROBOT_V3" {
			t.Fatal("原生格式识别错误")
		}
		body := `{"name":"` + ext + `","input_revision":"` + info.Revision + `","location":` + loc + `,"expected_format":"` + info.Format + `"}`
		mismatch := strings.Replace(body, info.Format, "LEROBOT_V3", 1)
		requireStatus(t, call(routes, "POST", consoleDatasets, consoleToken, consoleOrigin, ext+"-mismatch", mismatch), 400)
		created := call(routes, "POST", consoleDatasets, consoleToken, consoleOrigin, ext, body)
		registered := workflowResponse[struct {
			ID string `json:"dataset_id"`
		}](t, created, 201)
		previewURL := consoleDatasets + "/" + registered.ID + "/preview"
		page := workflowResponse[dataset.Preview](t, call(routes, "GET", previewURL, consoleToken, "", "", ""), 200)
		if ext == "db3" && (len(page.Topics) != 1 || page.Topics[0].Name != "/force" || page.Topics[0].Samples != 2) {
			t.Fatal("未展示清单中的话题和数量")
		}
		if len(page.Containers) != 1 || page.Containers[0].Name != strings.TrimPrefix(key, prefix) || page.Containers[0].Size != int64(len(data)) || page.Containers[0].Detail == "" || page.Format != info.Format || len(page.Samples) != 0 {
			t.Fatal("容器预览与实际文件不符")
		}
		request := testDatasetJSON(t, flowrun.Request{DatasetID: registered.ID, Revision: flow.Revision})
		flowURL := consoleWorkflows + "/" + flow.ID
		checkRun := workflowResponse[flowrun.Preflight](t, call(routes, "POST", flowURL+"/preflight", consoleToken, consoleOrigin, "", request), 200)
		if checkRun.Runnable || len(checkRun.Issues) != 1 || checkRun.Issues[0].NodeID != "input" {
			t.Fatal("未转换的原件不能直接运行")
		}
		// 重建服务实例，必须能从数据库继续此前登记的任务。
		repo := store.NewDatasetRepository(store.NewDatabase(db))
		accounts := account.NewAccountService(store.NewAccountRepository(store.NewDatabase(db)))
		worker := dataset.NewConversionWorker(dataset.NewDatasetService(repo, fixture, fixture, nil), accounts)
		convert := func() {
			t.Helper()
			ok, err := worker.ConvertNext(t.Context())
			if err != nil || !ok {
				t.Fatalf("未处理转换任务 %v", err)
			}
		}
		convert()
		detail := func() dataset.Dataset {
			t.Helper()
			return workflowResponse[dataset.Dataset](t, call(routes, "GET", consoleDatasets+"/"+registered.ID, consoleToken, "", "", ""), 200)
		}
		if ext == "h5" {
			failed := detail()
			if failed.Conversion == nil || failed.Conversion.State != dataset.Failed || !strings.Contains(failed.Conversion.Failure, "fps") {
				t.Fatalf("缺少帧率应保留失败原因 %+v", failed.Conversion)
			}
			requireStatus(t, call(routes, "POST", flowURL+"/runs", consoleToken, consoleOrigin, ext, request), 422)
			retryURL := consoleDatasets + "/" + registered.ID + "/conversion/retry"
			payload := `{"revision":"` + failed.Conversion.Revision + `"}`
			requireStatus(t, call(routes, "POST", retryURL, publicToken, consoleOrigin, "denied", payload), 401)
			requireStatus(t, call(routes, "POST", retryURL, consoleToken, "https://other.example", "wrong-origin", payload), 403)
			for range 2 {
				requireStatus(t, call(routes, "POST", retryURL, consoleToken, consoleOrigin, "retry", payload), 200)
			}
			convert()
			if detail().Conversion.Attempts != 2 {
				t.Fatal("重试回执必须去重")
			}
			// 补充时钟形成新修订，需要重新登记。
			sidecar := prefix + "pi_las.json"
			metadata := `{"fps":10,"task":"推拉"}`
			fixture.bodies[sidecar] = []byte(metadata)
			fixture.objects = append(fixture.objects, storage.Object{Key: sidecar, Hash: digest(metadata), Size: int64(len(metadata)), PutTime: 1})
			changed := call(routes, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", `{"location":`+loc+`}`)
			newInfo := workflowResponse[dataset.DirectoryCheck](t, changed, 200)
			body = strings.Replace(strings.Replace(body, info.Revision, newInfo.Revision, 1), `"name":"h5"`, `"name":"补充帧率"`, 1)
			created = call(routes, "POST", consoleDatasets, consoleToken, consoleOrigin, "new-h5", body)
			registered.ID = workflowResponse[dataset.Dataset](t, created, 201).ID
			previewURL = consoleDatasets + "/" + registered.ID + "/preview"
			request = testDatasetJSON(t, flowrun.Request{DatasetID: registered.ID, Revision: flow.Revision})
			convert()
		}
		ready := detail()
		if ready.Conversion == nil || ready.Conversion.State != dataset.Ready || ready.Format != "LEROBOT_V3" {
			t.Fatalf("转换没有生成就绪数据集 %+v", ready.Conversion)
		}
		checkRun = workflowResponse[flowrun.Preflight](t, call(routes, "POST", flowURL+"/preflight", consoleToken, consoleOrigin, "", request), 200)
		if !checkRun.Runnable || checkRun.Episodes != 1 || checkRun.Steps != 0 {
			t.Fatalf("%s 无法生成 LeRobot 索引 %+v", ext, checkRun.Issues)
		}
		runs := flowURL + "/runs"
		queued := workflowResponse[flowrun.View](t, call(routes, "POST", runs, consoleToken, consoleOrigin, ext, request), 202)
		_, pool := workflowFixture(t, db, fixture)
		finished := finishCacheRun(t, t.Context(), routes, pool, runs, queued.ID)
		if finished.Status != "COMPLETED" {
			t.Fatalf("%s 结果未发布 %s", ext, finished.Code)
		}
		verifyConvertedRecording(t, routes, fixture, finished.ResultID, ext)
		// 转换产物独立于原件，重新上传后仍交付原来的标准文件。
		for i, object := range fixture.objects {
			if object.Key == key {
				fixture.objects[i].PutTime++
			}
		}
		deliveryURL := consoleDatasets + "/" + finished.ResultID + "/export"
		requireStatus(t, call(routes, "PUT", deliveryURL, consoleToken, consoleOrigin, "", `{"connection_id":"delivery"}`), 200)
		assertWorkflowTaskCount(t, db, 0)
		list := call(routes, "GET", consoleDatasets, consoleToken, "", "", "")
		if !strings.Contains(list.Body.String(), info.Format) {
			t.Fatal("登记后未保留格式")
		}
		if ext == "mcap" {
			var result struct {
				Items []dataset.Dataset `json:"items"`
			}
			if err := json.Unmarshal(list.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			matched := false
			for _, item := range result.Items {
				if item.Conversion != nil && item.Conversion.Format == "MCAP" && item.RecordedAt != nil && item.DurationNS != nil {
					matched = item.RecordedAt.Equal(time.Unix(1704067200, 0)) && *item.DurationNS == 4500000000
				}
			}
			if !matched {
				t.Fatal("登记时丢失 ROS 2 清单时间")
			}
			meta := prefix + "metadata.yaml"
			original := fixture.bodies[meta]
			fixture.bodies[meta] = []byte(strings.Replace(string(original), "one.mcap", "bad.mcap", 1))
			requireStatus(t, call(routes, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", `{"location":`+loc+`}`), 400)
			fixture.bodies[meta] = original
		}
		fixture.bodies[key][0] = 0
		requireStatus(t, call(routes, "GET", previewURL, consoleToken, "", "", ""), 200)
		requireStatus(t, call(routes, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", `{"location":`+loc+`}`), 400)
	}
}

// verifyConvertedRecording 验证封存后的真实首末帧、可复用索引和唯一交付格式。
func verifyConvertedRecording(t *testing.T, routes http.Handler, fixture *deliveryBucket, id, ext string) {
	t.Helper()
	page := resultPreview(t, routes, id)
	if page.Format != "LEROBOT_V3" || len(page.Samples) != 1 {
		t.Fatal("输出应为一条 LeRobot Episode")
	}
	root := consoleDatasets + "/" + id
	url := root + "/preview/trajectory?episode=0&start=0&input_revision=" + page.Samples[0].Revision
	trajectory := workflowResponse[dataset.Trajectory](t, call(routes, "GET", url, consoleToken, "", "", ""), 200)
	if len(trajectory.Features) != 1 || len(trajectory.Features[0].Values) != 1 {
		t.Fatalf("%s 轨迹列不符", ext)
	}
	values := trajectory.Features[0].Values[0]
	if len(values) < 2 || values[0] != 0 || values[len(values)-1] != 1 {
		t.Fatalf("%s 未保留真实首末帧", ext)
	}
	if (ext == "h5") != (trajectory.Features[0].Key == "action") {
		t.Fatal("不得把观测伪造为动作")
	}
	requireStatus(t, call(routes, "PUT", root+"/export", consoleToken, consoleOrigin, "", `{"connection_id":"delivery"}`), 200)
	for _, file := range []string{"meta/info.json", "meta/tasks.parquet", "meta/episodes/chunk-000/file-000.parquet", framePath, "_SUCCESS.json"} {
		if len(fixture.files["output/workflow/exports/"+id+"/"+page.ResultRevision+"/"+file]) == 0 {
			t.Fatalf("缺少输出文件 %s", file)
		}
	}
	// 将交付目录作为新的云端输入，确保没有依赖服务内部的虚拟路径。
	location := datasetRoot
	location.Prefix += "reload-" + ext + "/"
	exported := map[string][]byte{}
	for key, body := range fixture.files {
		relative, ok := strings.CutPrefix(key, "output/workflow/exports/"+id+"/"+page.ResultRevision+"/")
		if !ok {
			continue
		}
		if strings.HasSuffix(key, "."+ext) {
			t.Fatal("导出混入原始容器")
		}
		exported[location.Prefix+relative] = body
		fixture.bodies[location.Prefix+relative] = body
	}
	fixture.objects = append(fixture.objects, storageFromBodies(exported).objects...)
	form := testDatasetJSON(t, directoryCheckForm{Location: location})
	check := call(routes, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", form)
	info := workflowResponse[dataset.DirectoryCheck](t, check, 200)
	if info.Format != "LEROBOT_V3" || info.Episodes != 1 {
		t.Fatal("交付目录无法作为 LeRobot 再次读取")
	}
	body := `{"name":"reload-` + ext + `","input_revision":"` + info.Revision + `","location":` + testDatasetJSON(t, location) + `,"expected_format":"LEROBOT_V3"}`
	created := call(routes, "POST", consoleDatasets, consoleToken, consoleOrigin, "reload-"+ext, body)
	registered := workflowResponse[dataset.Dataset](t, created, 201)
	reloaded := resultPreview(t, routes, registered.ID)
	url = consoleDatasets + "/" + registered.ID + "/preview/trajectory?episode=0&start=0&input_revision=" + reloaded.Samples[0].Revision
	loaded := workflowResponse[dataset.Trajectory](t, call(routes, "GET", url, consoleToken, "", "", ""), 200)
	if !reflect.DeepEqual(trajectory.Features, loaded.Features) {
		t.Fatal("重新登记后的轨迹与原结果不一致")
	}
}

// framePath 是共享写入器生成的首个轨迹分片。
const framePath = "data/chunk-000/file-000.parquet"

// captureArchive 检查实际下载的 ZIP 目录与 CRC，防止将传输原文当作数据集交付。
func captureArchive(t *testing.T, response *httptest.ResponseRecorder) map[string][]byte {
	t.Helper()
	requireStatus(t, response, 200)
	if response.Header().Get("Content-Type") != "application/zip" {
		t.Fatal("下载格式错误")
	}
	reader, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, file := range reader.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		files[file.Name] = data
	}
	for _, path := range []string{"meta/info.json", "meta/tasks.parquet", "meta/episodes/chunk-000/file-000.parquet", framePath} {
		if len(files[path]) == 0 {
			t.Fatal("缺少文件", path)
		}
	}
	return files
}

// TestCaptureVideoWorkflow 经设备入口写入 CDR，再由工作流重启读取已封存的相机和轨迹。
func TestCaptureVideoWorkflow(t *testing.T) {
	db := newMemberTestDatabase(t)
	objects := newManagedBucket(newEpisodeStorage(t))
	routes, _ := workflowFixture(t, db, objects)
	token := publicToken
	form := `{"name":"相机录制","api_key_id":"client"}`
	item := workflowResponse[capture.Summary](t, call(routes, "POST", capturesPath, consoleToken, consoleOrigin, "create", form), 201)
	send := func(key, body string, want int) {
		requireStatus(t, call(routes, "POST", devicePath+item.ID, token, "", key, body), want)
	}
	send("begin", `{"op":"begin","capture_id":"video","task":"抓取","clock":"monotonic","streams":[
		{"key":"front","kind":"ros2","encoding":"cdr","message_type":"sensor_msgs/msg/Image","topic":"/front","hz":10,"required":true},
		{"key":"joints","kind":"ros2","encoding":"cdr","message_type":"sensor_msgs/msg/JointState","topic":"/joint_states","hz":10,"required":true},
		{"key":"grip","kind":"action","encoding":"jsonl","fields":[{"name":"target","unit":"N","dtype":"float32"}],"hz":10,"required":true}
	]}`, 201)
	// CDR1 小端，空 frame_id，16×16 mono8，步长 16。
	header := []byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 16, 0, 0, 0, 16, 0, 0, 0, 6, 0, 0, 0, 'm', 'o', 'n', 'o', '8', 0, 0, 0, 16, 0, 0, 0, 0, 1, 0, 0}
	// JointState 包含两个位置和两个力矩，验证 Parquet 列表中的轴序。
	const joint = "AAEAAKYaNWvN7SMAAQAAAAAAAAACAAAACQAAAHNob3VsZGVyAAAAAAYAAABlbGJvdwAAAAIAAAAAAAAAMzMzMzMz0z9mZmZmZmbyPwAAAAACAAAAAAAAAAAAAAAAAAAAAAAAAA=="
	var actions strings.Builder
	var joints strings.Builder
	var rows strings.Builder
	for i := range 10 {
		data := append(header, bytes.Repeat([]byte{byte(20 * i)}, 256)...)
		fmt.Fprintf(&actions, "{\"t_ns\":\"%d\",\"values\":[%d]}\n", i*100000000, i)
		fmt.Fprintf(&joints, "{\"t_ns\":\"%d\",\"cdr_base64\":\"%s\"}\n", i*100000000, joint)
		fmt.Fprintf(&rows, "{\"t_ns\":\"%d\",\"cdr_base64\":\"%s\"}\n", i*100000000, base64.StdEncoding.EncodeToString(data))
	}
	// 相机、关节与设备控制指令共用同一个封存时钟。
	for key, payload := range map[string]string{"front": rows.String(), "joints": joints.String(), "grip": actions.String()} {
		part := fmt.Sprintf(`{"op":"part","capture_id":"video","key":%q,"seq":0,"start_ns":"0","end_ns":"1000000000","samples":10,"sha256":"%s","jsonl":%q}`, key, digest(payload), payload)
		send(key, part, 200)
	}
	const finish = `{"op":"finish","capture_id":"video","duration_ns":"1000000000","streams":[
		{"key":"front","parts":1,"samples":10},
		{"key":"joints","parts":1,"samples":10},
		{"key":"grip","parts":1,"samples":10}
	],"gaps":[]}`
	// 显式隔离编码器，失败时不能提交文件或占用幂等键，恢复后重试相同请求。
	t.Run("编码器不可用", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		response := call(routes, "POST", devicePath+item.ID, token, "", "finish", finish)
		requireStatus(t, response, 500)
		if strings.Contains(response.Body.String(), token) {
			t.Fatal("错误响应泄露设备凭证")
		}
		var count int64
		err := db.WithContext(t.Context()).Model(&entity.CaptureFile{}).Where("workspace_id = ? AND recording_id = ?", "workspace", item.ID).Count(&count).Error
		if err != nil || count != 0 {
			t.Fatal("编码失败写入了半成品")
		}
		requireStatus(t, call(routes, "GET", capturesPath+"/"+item.ID+"/download", consoleToken, "", "", ""), 404)
	})
	send("finish", finish, 200)
	path := capturesPath + "/" + item.ID
	files := captureArchive(t, call(routes, "GET", path+"/download", consoleToken, "", "", ""))
	if len(files["videos/observation.images.front/chunk-000/file-000.mp4"]) == 0 {
		t.Fatal("缺少相机文件")
	}
	reg := workflowResponse[struct {
		ID string `json:"dataset_id"`
	}](t, call(routes, "POST", path+"/register", consoleToken, consoleOrigin, "register", `{"name":"相机"}`), 201)
	change := workflow.Change{Name: "采集直连", Graph: graph.Canvas{Edges: []graph.Edge{{From: graph.InputNode, To: graph.OutputNode}}}}
	flow := workflowResponse[workflow.Detail](t, call(routes, "POST", consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change)), 201)
	runs := consoleWorkflows + "/" + flow.ID + "/runs"
	body := testDatasetJSON(t, flowrun.Request{Revision: flow.Revision, DatasetID: reg.ID})
	run := workflowResponse[flowrun.View](t, call(routes, "POST", runs, consoleToken, consoleOrigin, "capture-run", body), 202)
	routes, pool := workflowFixture(t, db, objects)
	runQueuedStep(t, t.Context(), pool)
	finished := workflowResponse[flowrun.View](t, call(routes, "GET", runs+"/"+run.ID, consoleToken, "", "", ""), 200)
	if finished.Status != "COMPLETED" {
		t.Fatalf("采集工作流未完成 %s %s", finished.Status, finished.Code)
	}
	for _, id := range []string{reg.ID, finished.ResultID} {
		detail := workflowResponse[dataset.Dataset](t, call(routes, "GET", consoleDatasets+"/"+id, consoleToken, "", "", ""), 200)
		if detail.Source != dataset.SourceCapture || detail.Location != (storage.Location{}) || detail.Format != "LEROBOT_V3" {
			t.Fatal("托管录制及其结果不得展示内部目录")
		}
		url := consoleDatasets + "/" + id + "/preview"
		index := workflowResponse[dataset.Preview](t, call(routes, "GET", url, consoleToken, "", "", ""), 200)
		if len(index.Samples) != 1 || index.Samples[0].Episode.Length != 10 || index.Samples[0].Episode.TrajectoryWindow == 0 || len(index.Samples[0].Episode.Cameras) != 1 {
			t.Fatal("相机或帧数与录制不符")
		}
		trajectoryURL := url + "/trajectory?episode=0&start=0&input_revision=" + index.Samples[0].Revision
		trajectory := workflowResponse[dataset.Trajectory](t, call(routes, "GET", trajectoryURL, consoleToken, "", "", ""), 200)
		if len(trajectory.Features) != 2 || len(trajectory.Timestamps) != 10 || trajectory.Timestamps[9] != 0.9 {
			t.Fatal("工作流与录制未共用 Episode 时间轴")
		}
		action := trajectory.Features[1]
		if action.Key != "action" || len(action.Values) != 1 || action.Names[0] != "grip.target" || action.Values[0][9] != 9 {
			t.Fatal("指令列与设备上传的数值不符")
		}
		state := trajectory.Features[0]
		if state.Key != "observation.state" || len(state.Values) != 4 || !strings.HasSuffix(state.Names[0], "position.shoulder") || state.Values[1][9] != 1.15 {
			t.Fatal("关节轨迹与封存的状态不符")
		}
		video := call(routes, "GET", url+"/video?episode=0&camera_key=observation.images.front&input_revision="+index.Samples[0].Revision, consoleToken, "", "", "")
		requireStatus(t, video, 200)
		if !bytes.Equal(video.Body.Bytes(), files["videos/observation.images.front/chunk-000/file-000.mp4"]) {
			t.Fatal("托管预览应读取封存的同一份 MP4")
		}
	}
	requireStatus(t, call(routes, "DELETE", consoleDatasets+"/"+reg.ID, consoleToken, consoleOrigin, "in-use", ""), 409)
	requireStatus(t, call(routes, "DELETE", consoleDatasets+"/"+finished.ResultID, consoleToken, consoleOrigin, "drop-result", ""), 200)
	requireStatus(t, call(routes, "DELETE", consoleDatasets+"/"+reg.ID, consoleToken, consoleOrigin, "drop-source", ""), 200)
}

// stoppedSealBucket 模拟已经存储轨迹后下一次写入暂时不可用。
type stoppedSealBucket struct {
	// deliveryBucket 复用现有可校验对象的内存夹具。
	*deliveryBucket
	stop bool
}

// WriteResult 仅在封存文件中注入一次可恢复的中断。
func (b *stoppedSealBucket) WriteResult(ctx context.Context, w string, loc storage.Location, key string, body []byte) (bool, error) {
	if b.stop && strings.Contains(key, "/lerobot/meta/") {
		return false, domain.Problem("STORAGE_UNAVAILABLE", "file", "测试中断")
	}
	return b.deliveryBucket.WriteResult(ctx, w, loc, key, body)
}

// TestCaptureFinishAfterSupplement 检查封存失败后补传的第三片能否正确进入数据集。
func TestCaptureFinishAfterSupplement(t *testing.T) {
	db := newMemberTestDatabase(t)
	b := &stoppedSealBucket{deliveryBucket: newManagedBucket(newEpisodeStorage(t)), stop: true}
	routes := assembleTestRoutes(t, db, b)
	token := publicToken
	form := `{"name":"测力","api_key_id":"client"}`
	created := workflowResponse[capture.Summary](t, call(routes, "POST", capturesPath, consoleToken, consoleOrigin, "create", form), 201)
	send := func(key, body string) *httptest.ResponseRecorder {
		return call(routes, "POST", devicePath+created.ID, token, "", key, body)
	}
	requireStatus(t, send("begin", beginForce), 201)
	requireStatus(t, send("p0", forcePart(0, 1)), 200)
	requireStatus(t, send("p1", forcePart(1, 2)), 200)
	requireStatus(t, send("finish", finishForce), 502)
	b.stop = false
	requireStatus(t, send("p2", forcePart(2, 3)), 200)
	more := strings.NewReplacer("2000000000", "3000000000", "\"parts\":2", "\"parts\":3", "\"samples\":2", "\"samples\":3").Replace(finishForce)
	for range 2 {
		reply := workflowResponse[capture.Reply](t, send("finish-3", more), 200)
		if reply.State != "SEALED" {
			t.Fatal("补传后未能封存或重放")
		}
	}
	raw := call(routes, "GET", capturesPath+"/"+created.ID+"/download", consoleToken, "", "", "")
	requireStatus(t, raw, 200)
	trajectory := captureArchive(t, raw)[framePath]
	frames, err := parquet.Read[struct {
		State float32 `parquet:"observation.state"`
	}](bytes.NewReader(trajectory), int64(len(trajectory)))
	if err != nil || len(frames) != 3 || frames[2].State != 3 {
		t.Fatal("下载的轨迹没有包含补传分片", err)
	}
}

// TestCaptureInterruptedControl 验证清单和分片计数完全相符时仍拒绝控制中断，不产生可下载的半成品。
func TestCaptureInterruptedControl(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, newManagedBucket(newEpisodeStorage(t)))
	form := `{"name":"中断录制","api_key_id":"client"}`
	create := call(routes, "POST", capturesPath, consoleToken, consoleOrigin, "create", form)
	item := workflowResponse[capture.Summary](t, create, 201)
	send := func(key, body string) *httptest.ResponseRecorder {
		return call(routes, "POST", devicePath+item.ID, publicToken, "", key, body)
	}
	const begin = `{"op":"begin","capture_id":"trial-008","task":"闭合夹爪","clock":"monotonic","streams":[
		{"key":"state","kind":"state","encoding":"jsonl","fields":[{"name":"opening","unit":"mm","dtype":"float32"}],"hz":10,"required":true},
		{"key":"target","kind":"action","encoding":"jsonl","fields":[{"name":"opening","unit":"mm","dtype":"float32"}],"hz":10,"required":true}
	]}`
	requireStatus(t, send("begin", begin), 201)
	for key, stamps := range map[string][]int{"state": {0, 1, 2, 3}, "target": {0, 3}} {
		var rows strings.Builder
		for _, i := range stamps {
			fmt.Fprintf(&rows, `{"t_ns":"%d","values":[%d]}`+"\n", i*100000000, 30-i)
		}
		payload := rows.String()
		part := fmt.Sprintf(`{"op":"part","capture_id":"trial-008","key":%q,"seq":0,"start_ns":"0","end_ns":"400000000","samples":%d,"sha256":"%s","jsonl":%q}`, key, len(stamps), digest(payload), payload)
		requireStatus(t, send(key, part), 200)
	}
	const finish = `{"op":"finish","capture_id":"trial-008","duration_ns":"400000000","streams":[
		{"key":"state","parts":1,"samples":4},{"key":"target","parts":1,"samples":2}
	],"gaps":[]}`
	rejected := send("finish", finish)
	requireStatus(t, rejected, 422)
	if !strings.Contains(rejected.Body.String(), "INVALID_SAMPLE") {
		t.Fatal("未返回采样异常")
	}
	status := workflowResponse[capture.Reply](t, send("", queryForce), 200)
	if status.State != "RECEIVING" {
		t.Fatal("错误封存中断录制")
	}
	requireStatus(t, call(routes, "GET", capturesPath+"/"+item.ID+"/download", consoleToken, "", "", ""), 404)
}
