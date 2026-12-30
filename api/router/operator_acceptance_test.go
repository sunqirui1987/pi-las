// 本文件用真实路由、临时 PostgreSQL 和视频分片验收 Make 程序，所有云请求均由显式替身应答。
package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/depth"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/precheck"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
	"github.com/sunqirui1987/pi-las/scripts/acceptance"
)

// acceptanceBucket 使用管理端实际创建的结果根，文件保留在测试进程内。
type acceptanceBucket struct {
	// deliveryBucket 会核对交付路径与内容。
	*deliveryBucket
}

// ReadLocations 使用实际写入的授权根校验录制访问。
func (b *acceptanceBucket) ReadLocations(ctx context.Context, workspace string) ([]storage.Location, error) {
	return b.grants.ReadLocations(ctx, workspace)
}

// Targets 按当前登录人读取独立结果授权。
func (b *acceptanceBucket) Targets(ctx context.Context, workspace string) ([]storage.Location, error) {
	locations, err := b.grants.ResultLocations(ctx, workspace)
	if err == nil && len(locations) == 1 {
		b.root = locations[0]
	}
	return locations, err
}

// TestOperatorAcceptance 从空连接开始，覆盖所有发布项、逐条跨卡片传值和七牛交付。
func TestOperatorAcceptance(t *testing.T) {
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	database := store.NewDatabase(db)
	accounts := account.NewAccountService(store.NewAccountRepository(database))
	admin := account.CreateInput{Email: "admin@example.test", Name: "验收管理员", Password: testPassword}
	if err := accounts.Bootstrap(t.Context(), admin); err != nil {
		t.Fatal(err)
	}
	grants, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	source := acceptanceRecording(t)
	source.grants = grants
	bucket := &acceptanceBucket{deliveryBucket: &deliveryBucket{
		datasetStorage: source,
		files:          make(map[string][]byte),
	}}
	cloud := &acceptanceCloud{media: make(map[string]bool)}
	routes, pool := assemblePublishedRoutes(t, db, bucket, &http.Client{Transport: cloud}, lasResolver{}, 1)
	logger := logging.New(io.Discard)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	var workers sync.WaitGroup
	workers.Go(func() {
		pool.Serve(logging.WithLogger(ctx, logger))
	})
	defer cancel()
	cfg := acceptance.Config{
		Gateway:  server.URL,
		Origin:   consoleOrigin,
		Email:    admin.Email,
		Password: testPassword,
		Confirm:  true,
		Video:    "https://video.example.test/clip.mp4",
		LASKey:   lasSecret,
		Model: acceptance.Model{
			BaseURL: "https://model.example.test/v1",
			Key:     fixtureModelKey,
			Default: "fixture-model",
		},
		Recording: acceptance.Bucket{
			Bucket:   "samples",
			Prefix:   "raw/episodes/",
			Endpoint: "https://s3.cn-south-1.qiniucs.com",
			Access:   "fixture-ak",
			Secret:   "fixture-sk",
		},
		Result: acceptance.Bucket{
			Bucket:   "outputs",
			Prefix:   "verified/",
			Endpoint: "https://s3.cn-south-1.qiniucs.com",
			Access:   "output-ak",
			Secret:   "output-sk",
		},
	}
	var logs bytes.Buffer
	fixture := &acceptance.Simulation{
		Transport: server.Client().Transport,
	}
	err = acceptance.Run(ctx, cfg, fixture, &logs)
	cancel()
	workers.Wait()
	for _, secret := range []string{testPassword, fixtureModelKey, lasSecret, cfg.Recording.Secret, cfg.Result.Secret, cfg.Video, "board-03", "https://", "tos://"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("验收日志泄露私有输入")
		}
	}
	t.Log(logs.String())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "通过 18，失败 0") || strings.Count(logs.String(), "导出 ") != 8 {
		t.Fatal("验收未覆盖全部模板与工作流")
	}
	if len(cloud.media) != 4 {
		t.Fatal("两个 LAS 算子均须分别收到两条不同的媒体来源")
	}
	if cloud.sopHints != 2 {
		t.Fatal("SOP 未收到上游动作结果")
	}
	verifyStorageOnly(t, cfg, server.Client().Transport)
}

// acceptanceCloud 只接受模拟连接，单个 worker 顺序检查真实派发正文。
type acceptanceCloud struct {
	sopHints    int
	motionHints int
	media       map[string]bool
}

// RoundTrip 以供应商协议返回模拟响应，未知请求一律失败。
func (m *acceptanceCloud) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	if r.URL.Host == "operator.las.cn-beijing.volces.com" && r.Header.Get("Authorization") == "Bearer "+lasSecret {
		return m.mockLakeCall(r)
	}
	if r.URL.String() != "https://model.example.test/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+fixtureModelKey {
		return nil, errors.New("非预期外发")
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	prompt := string(data)
	var text string
	switch {
	case strings.Contains(prompt, "你负责标注视频中的交互物品"):
		text = `{"objects":[]}`
	case strings.Contains(prompt, "你负责标注视频中的操作时序"):
		// 串联画布逐条传递物品结果，并行画布的动作请求应保持独立。
		if strings.Contains(prompt, "物品信息或动作词表：") {
			m.motionHints++
		}
		text = `{"task_description":"自动化动作样例","segments":[{"start":0,"end":1,"skill":"Pick","description":"拿起物品"}]}`
	case strings.Contains(prompt, "你负责从视频定位候选"):
		if strings.Contains(prompt, "自动化动作样例") {
			m.sopHints++
		}
		text = `{"segments":[]}`
	case strings.Contains(prompt, "仅基于本地统计"):
		text = `{"summary":"统计完整"}`
	case strings.Contains(prompt, "你是具身数据质检员"):
		count := 1
		if strings.Contains(prompt, "board-03") {
			count = 5
		}
		var reviews []string
		for i := 1; i <= count; i++ {
			reviews = append(reviews, fmt.Sprintf(`{"index":%d,"verdict":"PASS","evidence":"可见抓取动作","issues":[]}`, i))
		}
		text = `{"reviews":[` + strings.Join(reviews, ",") + `]}`
	default:
		return nil, errors.New("未识别模拟请求")
	}
	encoded, err := json.Marshal(text)
	if err != nil {
		return nil, err
	}
	return lasResponse(200, fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"content":%s}}]}`, encoded)), nil
}

// mockLakeCall 每次派发生成独立上游编号，只有查询才返回对应示例产物。
func (m *acceptanceCloud) mockLakeCall(r *http.Request) (*http.Response, error) {
	var req struct {
		Operator string `json:"operator_id"`
		Task     string `json:"task_id"`
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	if r.URL.Path == "/api/v1/submit" {
		for _, name := range []string{"sample-0.mp4", "sample-1.mp4"} {
			if bytes.Contains(body, []byte(name)) {
				m.media[req.Operator+"/"+name] = true
			}
		}
		return lasResponse(200, fmt.Sprintf(`{"metadata":{"task_id":"%s","task_status":"PENDING","business_code":"0"}}`, domain.ID("mock_"))), nil
	}
	if r.URL.Path != "/api/v1/poll" || !strings.HasPrefix(req.Task, "mock_") {
		return nil, errors.New("缺少上游任务编号")
	}
	var result json.RawMessage
	switch req.Operator {
	case depth.ID:
		result = depth.Definition().ExampleOutput
	case precheck.ID:
		result = precheck.Definition().ExampleOutput
	default:
		return nil, errors.New("未知 LAS 算子")
	}
	return lasResponse(200, fmt.Sprintf(`{"metadata":{"task_id":"%s","task_status":"COMPLETED","business_code":"0"},"data":%s}`, req.Task, result)), nil
}

// verifyStorageOnly 清空补建凭证复用既有连接，模拟所有受理被拒绝并核对无重发、无其他存储地址。
func verifyStorageOnly(t *testing.T, cfg acceptance.Config, transport http.RoundTripper) {
	t.Helper()
	cfg.Model = acceptance.Model{}
	cfg.LASKey = ""
	cfg.Recording.Access = ""
	cfg.Recording.Secret = ""
	cfg.Result.Access = ""
	cfg.Result.Secret = ""
	rejects := 0
	fixture := &acceptance.Simulation{Transport: annotationTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "GET" || strings.HasPrefix(r.URL.Path, "/internal/auth/") {
			return transport.RoundTrip(r)
		}
		defer r.Body.Close()
		if r.URL.Path != "/internal/operators/submit" && r.URL.Path != "/internal/workflows" {
			t.Error("重复写入配置、登记或意外受理")
			return lasResponse(409, `{"code":"CONFLICT"}`), nil
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		for _, forbidden := range []string{"tos://", ".volces.com", "output_tos_path", "YOUR_VIDEO_MODEL_ID"} {
			if bytes.Contains(data, []byte(forbidden)) {
				t.Error("仅七牛模式提交了未替换的样例或其他存储地址")
			}
		}
		rejects++
		return lasResponse(403, `{"code":"NO_ALLOWED_ROUTE","message":"private-rejection"}`), nil
	})}
	var logs bytes.Buffer
	err := acceptance.Run(t.Context(), cfg, fixture, &logs)
	if err == nil || rejects != 18 || !strings.Contains(logs.String(), "通过 0，失败 18") || strings.Contains(logs.String(), "private-rejection") {
		t.Fatal("仅七牛模式未正确复用配置、汇总全部失败或过滤上游正文")
	}
}

// acceptanceEpisode 在独立索引中声明每条可供 LAS 使用的模拟业务输入。
type acceptanceEpisode struct {
	episodeRow
	Annotations string `parquet:"pi_las/annotations"`
}

// acceptanceRecording 在双色视频索引中写入两个独立媒体标识，避免用固定样本掩盖串条。
func acceptanceRecording(t *testing.T) *datasetStorage {
	t.Helper()
	source := newVideoStorage(t)
	const key = "raw/episodes/meta/episodes/chunk-000/file-000.parquet"
	body := source.bodies[key]
	rows, err := parquet.Read[episodeRow](bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var indexed []acceptanceEpisode
	for _, row := range rows {
		url := fmt.Sprintf("https://video.example.test/sample-%d.mp4", row.Index)
		value := fmt.Sprintf(`{"video_url":%q,"inputs":[{"id":"video1","type":"input_video","video_uri":%q}]}`, url, url)
		annotations, err := json.Marshal([]dataset.Annotation{{ID: "las_media", Field: "media", ValueType: "object", Text: value}})
		if err != nil {
			t.Fatal(err)
		}
		indexed = append(indexed, acceptanceEpisode{episodeRow: row, Annotations: string(annotations)})
	}
	source.bodies[key] = parquetBytes(t, indexed)
	return storageFromBodies(source.bodies)
}
