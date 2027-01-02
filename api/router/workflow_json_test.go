// 本文件直接提交可复用的工作流 JSON，在临时工作台验证创建、运行、发布和交付。
package router_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	"github.com/sunqirui1987/pi-las/api/service/training"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/store"
)

// workflowExpectation 独立声明每条录制应产生的标注，避免从待测画布推导预期。
type workflowExpectation struct {
	operators  []string
	twoBatches bool
	useObjects bool
}

// TestWorkflowJSON 逐一读取创建请求，文件缺失或新文件没有验收断言时均失败。
func TestWorkflowJSON(t *testing.T) {
	const directory = "testdata/workflows"
	expected := map[string]workflowExpectation{
		"objects.json":              {operators: []string{objectTask}},
		"motion.json":               {operators: []string{actionTask}},
		"objects-motion.json":       {operators: []string{objectTask, actionTask}, useObjects: true},
		"parallel.json":             {operators: []string{objectTask, actionTask}},
		"append.json":               {twoBatches: true},
		"motion-audit.json":         {operators: []string{actionTask, "embodied_annotation_quality_check"}},
		"objects-motion-sop.json":   {operators: []string{objectTask, actionTask, sopTask}, useObjects: true},
		"append-parallel-join.json": {operators: []string{objectTask, actionTask}, twoBatches: true},
	}
	files, err := filepath.Glob(filepath.Join(directory, "*.json"))
	if err != nil || len(files) != len(expected) {
		t.Fatalf("工作流文件与验收场景不匹配，读取 %d 条，预期 %d 条，错误 %v", len(files), len(expected), err)
	}
	db := newMemberTestDatabase(t)
	bucket := twoBatchStorage(t)
	cloud := &acceptanceCloud{}
	routes, pool := assemblePublishedRoutes(t, db, bucket, &http.Client{Transport: cloud}, lasResolver{}, 1)
	connections, err := store.NewModelConnectionRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	_, err = connections.Save(t.Context(), domain.WorkspaceID, modelconnection.Update{
		BaseURL:      "https://model.example.test/v1",
		APIKey:       fixtureModelKey,
		DefaultModel: "fixture-model",
	})
	if err != nil {
		t.Fatal(err)
	}
	first := workflowRecording(t, db, routes)
	second := registerSecondBatch(t, routes)
	for _, path := range files {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			want, ok := expected[name]
			if !ok {
				t.Fatal("缺少该文件的验收预期")
			}
			flow := createWorkflowJSON(t, routes, path)
			request := flowrun.Request{
				Revision:    flow.Revision,
				Mode:        graph.ModeAll,
				Parallelism: 2,
				DatasetID:   first,
			}
			episodes := 2
			if want.twoBatches {
				request.Inputs = map[string]string{"second": second}
				episodes = 5
			}
			// 输入录制共用，按本次运行的增量区分串联提示与独立分支。
			motionBefore, sopBefore := cloud.motionHints, cloud.sopHints
			result := runWorkflowJSON(t, routes, pool, flow.ID, request, episodes, len(want.operators)*episodes)
			expectedHints := 0
			if want.useObjects {
				expectedHints = episodes
			}
			if cloud.motionHints-motionBefore != expectedHints {
				t.Fatal("动作请求的物品提示数量与连线预期不符")
			}
			if slices.Contains(want.operators, sopTask) && cloud.sopHints-sopBefore != episodes {
				t.Fatal("SOP 请求没有逐条收到动作标注")
			}
			preview := resultPreview(t, routes, result.ResultID)
			if len(preview.Samples) != episodes {
				t.Fatalf("发布结果有 %d 条，预期 %d 条", len(preview.Samples), episodes)
			}
			for index, sample := range preview.Samples {
				assertWorkflowSample(t, sample, index, request, want)
			}
			if slices.Contains(want.operators, "embodied_annotation_quality_check") {
				input := training.Request{
					Template: "python",
					Horizon:  2,
					IDs:      []string{result.ResultID},
				}
				check := call(routes, http.MethodPost, "/internal/training/preview", consoleToken, consoleOrigin, "", testDatasetJSON(t, input))
				report := workflowResponse[training.Plan](t, check, http.StatusOK)
				if report.Quality.SubtaskFrames == 0 || report.Quality.ReviewRequired != episodes {
					t.Fatal("动作分段或待复核结论未传到训练预检")
				}
			}
			target := consoleDatasets + "/" + result.ResultID + "/export"
			exported := call(routes, http.MethodPut, target, consoleToken, consoleOrigin, "", `{"connection_id":"delivery"}`)
			receipt := workflowResponse[dataset.ExportReceipt](t, exported, http.StatusOK)
			expectedFiles := 7
			if want.twoBatches {
				expectedFiles = 13
			}
			if receipt.Files != expectedFiles || len(bucket.files["output/workflow/exports/"+result.ResultID+"/"+preview.ResultRevision+"/_SUCCESS.json"]) == 0 {
				t.Fatal("交付文件数量有误或缺少完成清单")
			}
			t.Logf("%s · %d 条录制 · %d 步 · 交付 %d 个文件", flow.Name, episodes, len(result.Steps), receipt.Files)
		})
	}
}

// createWorkflowJSON 原样提交文件，重新读取已保存的绑定、连线次序和预览位置。
func createWorkflowJSON(t *testing.T, routes http.Handler, path string) workflow.Detail {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !operator.UniqueJSON(body) {
		t.Fatal("创建请求必须是无重复键的 JSON")
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", string(body))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	if flow.ID == "" || flow.Revision != 1 {
		t.Fatal("未创建独立的工作流初始版本")
	}
	read := call(routes, http.MethodGet, consoleWorkflows+"/"+flow.ID, consoleToken, "", "", "")
	saved := workflowResponse[workflow.Detail](t, read, http.StatusOK)
	if !reflect.DeepEqual(saved, flow) {
		t.Fatal("重新读取的工作流与创建回执不一致")
	}
	return saved
}

// runWorkflowJSON 以服务端预检基准受理新版本，重放同一请求后只推进原运行。
func runWorkflowJSON(t *testing.T, routes http.Handler, pool *taskqueue.Pool, id string, request flowrun.Request, episodes, steps int) flowrun.View {
	t.Helper()
	path := consoleWorkflows + "/" + id
	checked := call(routes, http.MethodPost, path+"/preflight", consoleToken, consoleOrigin, "", testDatasetJSON(t, request))
	estimate := workflowResponse[flowrun.Preflight](t, checked, http.StatusOK)
	if !estimate.Runnable || estimate.Estimate == nil || estimate.Basis == "" || estimate.Episodes != episodes || estimate.Steps != steps {
		t.Fatalf("预检与预期不符，预期 %d 条、%d 步，问题 %v", episodes, steps, estimate.Issues)
	}
	request.Basis = estimate.Basis
	body := testDatasetJSON(t, request)
	runs := path + "/runs"
	// submit 固定同一幂等键，避免重试多发模型请求。
	submit := func() flowrun.View {
		t.Helper()
		response := call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, id, body)
		return workflowResponse[flowrun.View](t, response, http.StatusAccepted)
	}
	accepted := submit()
	if accepted.ID == "" || submit().ID != accepted.ID {
		t.Fatal("重复提交未返回原运行")
	}
	result := finishCacheRun(t, t.Context(), routes, pool, runs, accepted.ID)
	if result.Status != "COMPLETED" || len(result.Steps) != steps || result.ResultID == "" {
		t.Fatalf("结算异常，状态 %s，原因 %s，完成 %d 步", result.Status, result.Code, len(result.Steps))
	}
	return result
}

// assertWorkflowSample 逐条核对追加来源、连续序号、标注归属和动作轨道。
func assertWorkflowSample(t *testing.T, sample dataset.PreviewSample, index int, request flowrun.Request, want workflowExpectation) {
	t.Helper()
	if sample.Episode.Index != int64(index) {
		t.Fatalf("第 %d 条结果编号错误", index)
	}
	if want.twoBatches {
		origin := dataset.Origin{DatasetID: request.DatasetID, SourceKey: request.DatasetID, Episode: int64(index)}
		if index >= 2 {
			origin = dataset.Origin{DatasetID: request.Inputs["second"], SourceKey: request.Inputs["second"], Episode: int64(index - 2)}
		}
		if sample.Origin == nil || *sample.Origin != origin {
			t.Fatalf("第 %d 条结果的原始录制错位", index)
		}
	}
	var actual []string
	for _, annotation := range sample.Annotations {
		actual = append(actual, annotation.OperatorID)
	}
	expected := slices.Clone(want.operators)
	slices.Sort(actual)
	slices.Sort(expected)
	if !slices.Equal(actual, expected) {
		t.Fatalf("第 %d 条结果的算子标注不符，得到 %v，预期 %v", index, actual, expected)
	}
	if slices.Contains(expected, actionTask) && len(sample.Episode.ActionSegments) != 1 {
		t.Fatalf("第 %d 条动作时间线不完整", index)
	}
}

// acceptanceCloud 只接受模拟连接，单个 worker 顺序检查真实派发正文。
type acceptanceCloud struct {
	sopHints    int
	motionHints int
}

// RoundTrip 以供应商协议返回模拟响应，未知请求一律失败。
func (m *acceptanceCloud) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	if r.URL.String() != "https://model.example.test/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+fixtureModelKey {
		return nil, errors.New("非预期外发")
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	prompt := string(data)
	// 用最后的返回模板识别场景，避免上游上下文或开头的描述影响模拟分派。
	_, format, ok := strings.Cut(prompt, "【输出格式】")
	if !ok {
		return nil, errors.New("标注请求缺少输出格式")
	}
	var text string
	switch {
	case strings.Contains(format, `\"objects\":`):
		text = `{"objects":[]}`
	case strings.Contains(format, `\"task_description\":`):
		// 串联画布逐条传递物品结果，并行画布的动作请求应保持独立。
		if strings.Contains(prompt, "物品信息或动作词表：") {
			m.motionHints++
		}
		text = `{"task_description":"自动化动作样例","segments":[{"start":0,"end":1,"skill":"Pick","description":"拿起物品","subtask":"拿起蓝色方块"}]}`
	case strings.Contains(format, `\"segments\":`):
		if strings.Contains(prompt, "自动化动作样例") {
			m.sopHints++
		}
		text = `{"segments":[]}`
	case strings.Contains(format, `\"reviews\":`):
		if !strings.Contains(prompt, "拿起蓝色方块") {
			return nil, errors.New("质检请求未包含上游子任务指令")
		}
		text = `{"reviews":[{"index":1,"verdict":"REVIEW","evidence":"物品被夹爪遮挡","issues":[]}]}`
	default:
		return nil, errors.New("未识别模拟请求")
	}
	encoded, err := json.Marshal(text)
	if err != nil {
		return nil, err
	}
	return lasResponse(200, fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"content":%s}}]}`, encoded)), nil
}
