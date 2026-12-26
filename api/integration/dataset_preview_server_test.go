// 本文件按显式配置启动供人工点验的回环网关，不影响生产装配。
package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// recordingPreviewStorage 只为本地点验补充样例目录的浏览，实际文件内容来自仓库。
type recordingPreviewStorage struct {
	*datasetStorage
}

// ListDirectories 返回当前前缀下唯一的直接子目录，小型夹具不需要翻页。
func (s recordingPreviewStorage) ListDirectories(ctx context.Context, project string, location kodo.Location, marker string) (kodo.DirectoryPage, error) {
	if err := s.AuthorizeRead(ctx, project, location); err != nil {
		return kodo.DirectoryPage{}, err
	}
	page := kodo.DirectoryPage{Prefixes: []string{}}
	if marker != "" {
		return page, nil
	}
	s.sourceMu.RLock()
	defer s.sourceMu.RUnlock()
	seen := make(map[string]bool)
	for _, object := range s.objects {
		relative, matches := strings.CutPrefix(object.Key, location.Prefix)
		segment, _, isDirectory := strings.Cut(relative, "/")
		if !matches || !isDirectory || seen[segment] {
			continue
		}
		seen[segment] = true
		page.Prefixes = append(page.Prefixes, location.Prefix+segment+"/")
	}
	sort.Strings(page.Prefixes)
	return page, nil
}

// TestServeDatasetPreview 只在显式启用时监听回环地址，使用已迁移的专用点验库。
func TestServeDatasetPreview(t *testing.T) {
	configPath := os.Getenv("PILAS_DATASET_PREVIEW_CONFIG")
	if configPath == "" {
		t.Skip("仅在手动数据集点验时启动")
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := config.LoadMigration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if admin.Email == "" || !localPreviewConfig(cfg) {
		t.Fatal("点验需要回环地址、初始化账号和 pilas_dataset_preview_ 开头的专用 PostgreSQL 库")
	}
	db, err := model.InitDB(t.Context(), cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := model.CloseDB(db); err != nil {
			t.Error(err)
		}
	})
	if err := migration.Check(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	first, second := datasetRoot, datasetRoot
	first.Prefix += "project1/"
	second.Prefix += "project2/"
	objects := localRecordingStorage(t, first, "project1")
	extra := localRecordingStorage(t, second, "project2")
	objects.objects = append(objects.objects, extra.objects...)
	for key, body := range extra.bodies {
		objects.bodies[key] = body
	}
	routes := assembleFixtureRoutes(t, db, cfg.ConsoleOrigin, recordingPreviewStorage{objects}, nil, nil, nil, nil)
	seedDatasetPreview(t, routes, cfg.ConsoleOrigin, admin, []kodo.Location{first, second})
	serveDatasetPreview(t, cfg.ListenAddress, routes)
}

// localPreviewConfig 拒绝公网地址及普通应用库，避免夹具写入现有工作台。
func localPreviewConfig(cfg config.Config) bool {
	gateway, _, err := net.SplitHostPort(cfg.ListenAddress)
	if err != nil || !net.ParseIP(gateway).IsLoopback() {
		return false
	}
	origin, err := url.Parse(cfg.ConsoleOrigin)
	if err != nil || origin.Scheme != "http" || !previewLoopback(origin.Hostname()) {
		return false
	}
	db, err := url.Parse(cfg.DatabaseURL)
	return err == nil && previewLoopback(db.Hostname()) && strings.HasPrefix(db.Path, "/pilas_dataset_preview_")
}

// previewLoopback 只接受本机名或显式回环 IP。
func previewLoopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// seedDatasetPreview 通过真实登录、目录校验和登记路由生成供点验的样例。
func seedDatasetPreview(t *testing.T, routes http.Handler, origin string, admin config.AdminConfig, locations []kodo.Location) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/internal/auth/login", strings.NewReader(testDatasetJSON(t, map[string]string{
		"email": admin.Email, "password": admin.Password,
	})))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", origin)
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	requireStatus(t, response, http.StatusOK)
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("点验登录应返回单个会话 Cookie")
	}
	defer func() {
		logout := previewPost(routes, origin, "/internal/auth/logout", "", "", cookies[0])
		requireStatus(t, logout, http.StatusNoContent)
	}()
	for index, location := range locations {
		body := testDatasetJSON(t, dataset.Registration{Format: dataset.LeRobotV3, Location: &location})
		checked := previewPost(routes, origin, consoleDatasets+"/directory-check", "", body, cookies[0])
		requireStatus(t, checked, http.StatusOK)
		var check dataset.DirectoryCheck
		if err := json.Unmarshal(checked.Body.Bytes(), &check); err != nil || check.Episodes == 0 {
			t.Fatal("本地录制必须包含可预览的 Episode")
		}
		name := fmt.Sprintf("本地样例 · project%d", index+1)
		input := dataset.DirectoryImport{Name: name, Format: dataset.LeRobotV3, Location: &location, Revision: check.Revision}
		receipt := previewPost(routes, origin, consoleDatasets, fmt.Sprintf("preview-recording-%d", index+1), testDatasetJSON(t, input), cookies[0])
		requireStatus(t, receipt, http.StatusCreated)
	}
	input := dataset.DirectoryImport{Name: "本地样例 · 可试删", Format: dataset.LeRobotV3}
	receipt := previewPost(routes, origin, consoleDatasets, "preview-unbound", testDatasetJSON(t, input), cookies[0])
	requireStatus(t, receipt, http.StatusCreated)
}

// previewPost 通过精确原点与会话 Cookie 调用点验网关的控制台路由。
func previewPost(routes http.Handler, origin, path, key, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", origin)
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	return response
}

// serveDatasetPreview 在终端等待 Ctrl-C，停止接入并释放当前监听端口。
func serveDatasetPreview(t *testing.T, address string, routes http.Handler) {
	t.Helper()
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{Addr: address, Handler: routes, ReadHeaderTimeout: 5 * time.Second}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("本地录制点验网关已监听", address)
	finished := make(chan error, 1)
	go func() {
		finished <- server.Serve(listener)
	}()
	select {
	case err := <-finished:
		t.Fatal(err)
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			t.Fatal(err)
		}
		if err := <-finished; !errors.Is(err, http.ErrServerClosed) {
			t.Fatal(err)
		}
	}
}
