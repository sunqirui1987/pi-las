//go:build sdkcheck

// 本文件从两份公开实录经真实路由下载接入包，在本机回环地址使用发行包按需读取。
package router_test

import (
	"io/fs"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/training"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestTrainingSDK 只运行服务端内嵌的受控例程，用临时目录隔离生成的训练文件。
func TestTrainingSDK(t *testing.T) {
	bodies := make(map[string][]byte)
	var originals []string
	for _, src := range []struct{ prefix, folder string }{
		{"episodes", "so101-d1v2-cube-pick-place-full"},
		{"second", "so101-d3v1-pen-cup-full"},
	} {
		dir := filepath.Join("../../test_data/episodes", src.folder)
		originals = append(originals, dir)
		err := fs.WalkDir(os.DirFS(dir), ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return err
			}
			bodies["raw/"+src.prefix+"/"+name] = data
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	db := newMemberTestDatabase(t)
	objects := storageFromBodies(bodies)
	grants, err := store.NewKodoRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	objects.grants = grants
	routes := assembleTestRoutes(t, db, objects)
	ids := []string{workflowRecording(t, db, routes), registerSecondBatch(t, routes)}
	server := httptest.NewServer(routes)
	defer server.Close()
	home := t.TempDir()
	dir := home
	token := publicToken
	// 通过训练机 Python 解压官网示例，避免测试自行实现另一套读取规则。
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "python", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PILAS_BASE_URL="+server.URL, "PILAS_API_KEY="+token, "HOME="+home)
		result, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("训练机读取失败 %v %s", err, result)
		}
		t.Log(string(result))
	}
	for _, template := range []string{"pi07", "lingbot", "python"} {
		input := training.Request{IDs: ids, Template: template, Horizon: 16, Validation: 25}
		preview := call(routes, "POST", "/internal/training/preview", consoleToken, consoleOrigin, "", testDatasetJSON(t, input))
		input.Revision = workflowResponse[training.Plan](t, preview, 200).Revision
		response := call(routes, "POST", "/internal/training/plans", consoleToken, consoleOrigin, template, testDatasetJSON(t, input))
		plan := workflowResponse[training.Plan](t, response, 201)
		grant := call(routes, "POST", "/internal/training/plans/"+plan.ID+"/key", consoleToken, consoleOrigin, "issue-"+template, `{"api_key_id":"client"}`)
		requireStatus(t, grant, 200)
		run("-m", "pilas_dataset", "--url", server.URL, "--plan", plan.ID, "--examples", template)
		dir = filepath.Join(dir, template)
		run("check_data.py")
		if template == "python" {
			run("pytorch.py")
		} else {
			run(template + ".py")
		}
		if template == "lingbot" {
			run("lingbot.py", "--convert")
			checkPublication(t, filepath.Join(dir, "lingbot-data"), originals...)
		}
		dir = filepath.Dir(dir)
	}
}

// checkPublication 对同一发布产物分别运行 SDK 校验和显式指定的离线官方加载器。
func checkPublication(t *testing.T, root string, originals ...string) {
	t.Helper()
	args := []string{"testdata/verify_publication.py", root}
	check := exec.CommandContext(t.Context(), "python", append(args, originals...)...)
	if out, err := check.CombinedOutput(); err != nil {
		t.Fatalf("交付核验失败 %v %s", err, out)
	}
	if python := os.Getenv("PILAS_TEST_LEROBOT_PYTHON"); python != "" {
		cmd := exec.CommandContext(t.Context(), python, append(args, "--official")...)
		cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "HF_HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("官方读取失败 %v %s", err, out)
		}
		t.Log("官方 LeRobot 已读取发布数据首尾帧")
	}
}
