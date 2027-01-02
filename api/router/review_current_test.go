// 本文件通过真实路由和 PostgreSQL 验证同链接校对。七牛对象由可中断的内存存储提供。
package router_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/training"
)

// TestReviewCurrentDataset 覆盖首次建轨、重复提交、并发编辑和服务重启后按发布时标注取数。
func TestReviewCurrentDataset(t *testing.T) {
	db := newMemberTestDatabase(t)
	bucket := newManagedBucket(newEpisodeStorage(t))
	routes, _ := workflowFixture(t, db, bucket)
	id := workflowRecording(t, db, routes)
	endpoint := consoleDatasets + "/" + id + "/reviews"
	raw := resultPreview(t, routes, id)
	sample := raw.Samples[0]
	// publish 通过工作台发布并绑定训练机授权，后续不复用预检结果。
	publish := func(key string) string {
		t.Helper()
		const base = "/internal/training/"
		request := training.Request{IDs: []string{id}, Template: "python", Horizon: 1}
		response := call(routes, "POST", base+"preview", consoleToken, consoleOrigin, "", testDatasetJSON(t, request))
		request.Revision = workflowResponse[training.Plan](t, response, 200).Revision
		response = call(routes, "POST", base+"plans", consoleToken, consoleOrigin, key, testDatasetJSON(t, request))
		plan := workflowResponse[training.Plan](t, response, 201)
		requireStatus(t, call(routes, "POST", base+"plans/"+plan.ID+"/key", consoleToken, consoleOrigin, key+"-bind", `{"api_key_id":"client"}`), 200)
		return plan.ID
	}
	// read 走公开训练入口，每次请求都必须重新解析该计划的清单。
	read := func(plan string, status int) dataset.PreviewSample {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/training/"+plan+"/set-01/index", nil)
		req.Header.Set("Authorization", "Bearer "+publicToken)
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		requireStatus(t, rec, status)
		if status != http.StatusOK {
			return dataset.PreviewSample{}
		}
		return workflowResponse[dataset.TrainingIndex](t, rec, status).Episodes[0].Sample
	}
	// body 只提交打开编辑器时的修订和校对内容，不接受客户指定的云路径。
	body := func(base, subtask string) string {
		t.Helper()
		text := fmt.Sprintf(`{"task_description":"整理","segments":[{"start":0,"end":0.01,"skill":"接触","description":"触碰","subtask":%q}]}`, subtask)
		change := dataset.Correction{Episode: sample.Episode.Index, Revision: sample.Revision, ID: "manual/actions", Text: &text}
		return testDatasetJSON(t, dataset.Review{Base: &base, Changes: []dataset.Correction{change}})
	}
	original := publish("original")
	repeated := publish("repeated")
	if repeated == original || len(bucket.files) != 1 {
		t.Fatal("同一选集应独立授权且只保存一份云清单")
	}
	for key, data := range bucket.files {
		if !strings.HasPrefix(key, "output/train/") || !strings.HasSuffix(key, "/manifest.json") {
			t.Fatal("重复发布写出了训练清单之外的对象")
		}
		bucket.files[key] = make([]byte, len(data))
		read(repeated, 409)
		bucket.files[key] = data
	}
	read(original, 200)
	first := body(raw.ResultRevision, "碰到盒子")
	for range 2 {
		response := call(routes, "POST", endpoint, consoleToken, consoleOrigin, "initial", first)
		if workflowResponse[dataset.Dataset](t, response, 201).ID != id {
			t.Fatal("校对或重放改变了数据集编号")
		}
	}
	current := resultPreview(t, routes, id)
	if current.ResultRevision == "" || current.Samples[0].Episode.ActionSegments[0].Subtask != "碰到盒子" {
		t.Fatal("刷新未读取编辑后的清单")
	}
	requireStatus(t, call(routes, "POST", endpoint, consoleToken, consoleOrigin, "stale", first), 409)
	before := publish("before")
	inputs := []string{body(current.ResultRevision, "向前移动夹爪"), body(current.ResultRevision, "向下移动夹爪")}
	responses := parallelCalls(2, func(i int) *httptest.ResponseRecorder {
		return call(routes, "POST", endpoint, consoleToken, consoleOrigin, fmt.Sprintf("race-%d", i), inputs[i])
	})
	if !(responses[0].Code == 201 && responses[1].Code == 409 || responses[0].Code == 409 && responses[1].Code == 201) {
		t.Fatalf("并发保存应只有一次成功，得到 %d 和 %d", responses[0].Code, responses[1].Code)
	}
	after := publish("after")
	routes, _ = workflowFixture(t, db, bucket)
	latest := resultPreview(t, routes, id)
	if latest.ResultRevision == current.ResultRevision || len(read(original, 200).Episode.ActionSegments) != len(sample.Episode.ActionSegments) ||
		read(before, 200).Episode.ActionSegments[0].Subtask != "碰到盒子" || read(after, 200).Episode.ActionSegments[0].Subtask != latest.Samples[0].Episode.ActionSegments[0].Subtask {
		t.Fatal("训练版本未固定到发布时的清单")
	}
	checked := false
	for key, data := range bucket.files {
		if !strings.HasPrefix(key, "output/workflow/") && !strings.HasPrefix(key, "output/train/") || !strings.HasSuffix(key, "/manifest.json") {
			t.Fatal("校对或发布产生了额外的录制副本")
		}
		if strings.HasSuffix(key, "/"+current.ResultRevision+"/manifest.json") {
			checked = true
			bucket.files[key] = make([]byte, len(data))
			read(before, 409)
			read(after, 200)
			bucket.files[key] = data
		}
	}
	if !checked {
		t.Fatal("找不到历史清单")
	}
	bucket.root.Prefix = "revoked/"
	read(before, 403)
}
