// 本文件使用真实任务队列和 PostgreSQL，模型请求显式替换为受控应答。
package router_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/annotationquality"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestAnnotationQuality 验证不依赖 LAS 的直接调用、模型派发、回执隔离和未知结果恢复。
func TestAnnotationQuality(t *testing.T) {
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	connections, err := store.NewModelConnectionRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&logs))
	def, err := annotationquality.Definition().WithExampleModel("video-fixture")
	if err != nil {
		t.Fatal(err)
	}
	id := def.ID
	payload := string(def.ExampleInput)
	calls := 0
	client := &http.Client{Transport: annotationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://model.example.test/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+fixtureModelKey || strings.Count(logs.String(), "operator.dispatch_recorded") != calls {
			t.Fatal("只允许已持久化派发的模型连接请求")
		}
		raw, err := io.ReadAll(r.Body)
		expected := "summary-fixture"
		if calls == 1 {
			expected = "video-fixture"
		}
		if err != nil || !bytes.Contains(raw, []byte(`"model":"`+expected+`"`)) || bytes.Contains(raw, []byte("ark_api_key")) {
			t.Fatal("必须透传请求模型，不附加其他凭证")
		}
		if calls == 3 {
			return nil, io.ErrUnexpectedEOF
		}
		content := `{"summary":"本批全部通过"}`
		if calls == 1 {
			if !bytes.Contains(raw, []byte(def.VideoDemo.Before)) || !bytes.Contains(raw, []byte("board-03")) {
				t.Fatal("未向模型传递视频和原始标注")
			}
			var reviews []string
			for i := 1; i <= 5; i++ {
				reviews = append(reviews, fmt.Sprintf(`{"index":%d,"verdict":"PASS","evidence":"画面中可见相应操作","issues":[]}`, i))
			}
			reviews[2] = `{"index":3,"verdict":"REJECT","evidence":"出现两个独立动作","issues":[{"issue_type":"missing_split","severity":"high","suggestion":"复核切分点"}]}`
			content = `{"reviews":[` + strings.Join(reviews, ",") + `]}`
		} else if bytes.Contains(raw, []byte("video_url")) || bytes.Contains(raw, []byte("private-case")) || !bytes.Contains(raw, []byte("total_cases")) {
			t.Fatal("批次只应发送统计数据")
		}
		return lasResponse(200, fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"content":%s}}]}`, mustJSONText(t, content))), nil
	})}
	routes, pool := assembleVideoTaskRoutes(t, db, nil, client, lasResolver{})
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "no-model", id, payload, true), 403)
	settings := modelconnection.Update{BaseURL: "https://model.example.test/v1", APIKey: fixtureModelKey, DefaultModel: "different-default"}
	if _, err := connections.Save(ctx, domain.WorkspaceID, settings); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "no-confirm", id, payload, false), 400)
	accepted := submitOperator(routes, memberOperators, consoleToken, "quality-run", id, payload, true)
	task := taskReceipt(t, accepted, 202, "PENDING").Metadata.ID
	if replay := submitOperator(routes, memberOperators, consoleToken, "quality-run", id, payload, true); replay.Body.String() != accepted.Body.String() {
		t.Fatal("幂等提交必须重放原任务")
	}
	runQueuedStep(t, ctx, pool)
	routes, pool = assembleVideoTaskRoutes(t, db, nil, client, lasResolver{})
	output := taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, id, task), 200, "COMPLETED").Data
	if !json.Valid(output) || !bytes.Contains(output, []byte(`"pass_rate":0.8`)) || !bytes.Contains(output, []byte(`"missing_split_segments":1`)) || !bytes.Contains(output, []byte(`"verdict":"REJECT"`)) {
		t.Fatal("参考任务须按五段统计，业务拒绝与执行成功同时呈现")
	}
	requireStatus(t, pollOperator(routes, clientOperators, publicToken, id, task), 404)
	requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", lasSettingsBody), 200)
	const batch = `{"model_name":"summary-fixture","template_name":"batch_report","inputs":{"batch":{"results":[{"case_id":"private-case","audit_result":{"verdict":"PASS"}}]}}}`
	for _, state := range []string{"COMPLETED", "FAILED"} {
		ticket := taskReceipt(t, submitOperator(routes, clientOperators, publicToken, "quality-"+state, id, batch, false), 202, "PENDING")
		runQueuedStep(t, ctx, pool)
		result := taskReceipt(t, pollOperator(routes, clientOperators, publicToken, id, ticket.Metadata.ID), 200, state)
		if state == "FAILED" && result.Metadata.Code != "MODEL_RESULT_UNKNOWN" {
			t.Fatal("派发结果未知时不得重试")
		}
	}
	requireIdleQueue(t, ctx, pool)
	if calls != 3 || !strings.Contains(logs.String(), task) || !strings.Contains(logs.String(), accepted.Header().Get("X-Request-ID")) {
		t.Fatal("派发次数或任务日志关联错误")
	}
	for _, secret := range []string{fixtureModelKey, "board-03", "private-case", "出现两个独立动作", def.VideoDemo.Before} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("日志泄露质检内容")
		}
	}
	settings.APIKey = "new-model-key"
	if _, err := connections.Save(ctx, domain.WorkspaceID, settings); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, submitOperator(routes, clientOperators, publicToken, "after-rotation", id, payload, false), 202)
}
