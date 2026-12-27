// 本文件用真实 PostgreSQL、FFmpeg 和控制台路由验证内置标注，模型网络显式替换。
package main_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/execution"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/store"
)

// modelTransport 仅在测试中替换 HTTPS 发送，仍运行真实模型客户代码。
type modelTransport func(*http.Request) (*http.Response, error)

// RoundTrip 记录单次请求并返回测试结果。
func (send modelTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return send(r)
}

// TestEmbodiedCaptionWorkflow 验证一条数据集链、每段视频的边界、隔离测试和连接变更。
func TestEmbodiedCaptionWorkflow(t *testing.T) {
	var f *executionFixture
	calls := 0
	rotate := false
	client := &http.Client{Transport: modelTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.String() != "https://seed.example.test/v1/chat/completions" || req.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Fatalf("模型请求路径或鉴权不符合预期")
		}
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Content []struct {
					Type  string `json:"type"`
					Text  string `json:"text"`
					Video struct {
						URL string  `json:"url"`
						FPS float64 `json:"fps"`
					} `json:"video_url"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != embodiedcaption.ModelID || len(body.Messages) != 1 || len(body.Messages[0].Content) != 2 {
			t.Fatal("必须向精确模型发送单段视频和文字")
		}
		parts := body.Messages[0].Content
		if parts[0].Type != "video_url" || parts[0].Video.FPS != 4 || parts[1].Type != "text" || !strings.Contains(parts[1].Text, "6.000000 秒") {
			t.Fatal("视频类型、采样值或相对时间约定不正确")
		}
		video, ok := strings.CutPrefix(parts[0].Video.URL, "data:video/mp4;base64,")
		if !ok {
			t.Fatal("不得发送源地址或整包录制")
		}
		clip, err := base64.StdEncoding.DecodeString(video)
		if err != nil {
			t.Fatal(err)
		}
		red := calls%2 == 1
		assertEpisodeColor(t, clip, red)
		if rotate && !red {
			f.saveModelConnection(t, "rotated-key")
		}
		object := "蓝色积木"
		if red {
			object = "红色积木"
		}
		content := fmt.Sprintf(`{"task_description":%q,"segments":[{"start":1.5,"end":2,"skill":"grasp","description":%q}]}`, object, object)
		result := testExecutionJSON(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": content}}}})
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(result))}, nil
	})}
	f = newExecutionFixtureWithModel(t, client)
	settings := "/internal/admin/model-connection"
	requireStatus(t, call(f.routes, http.MethodGet, settings, consoleToken, "", "", ""), http.StatusForbidden)
	requireStatus(t, keyedConsoleRequest(f.routes, http.MethodPut, settings, f.admin, "https://other.example.test", "foreign", "{}"), http.StatusForbidden)
	requireStatus(t, keyedConsolePost(f.routes, "/internal/admin/operators", f.admin, consoleOrigin, "removed", "{}"), http.StatusNotFound)
	f.activate(t)

	workflow := "/internal/workflows/" + f.publishWorkflow(t) + "/runs"
	body := f.consoleRunBody(f.input.ID, testResultRoot.ConnectionID)
	queued := decodeExecution(t, call(f.routes, http.MethodPost, workflow, consoleToken, consoleOrigin, "caption", body), http.StatusAccepted)
	f.process(t)
	result := decodeExecution(t, call(f.routes, http.MethodGet, workflow+"/"+queued.ID, consoleToken, "", "", ""), http.StatusOK)
	if result.Status != execution.Succeeded || result.Output == nil || result.Output.EpisodeCount != 2 || calls != 6 {
		t.Fatalf("两节点都应标注两个 Episode：calls=%d, failure=%+v", calls, result.Failure)
	}
	output, err := f.datasets.Dataset(t.Context(), domain.WorkspaceID, result.Output.DatasetID)
	if err != nil || output.Format != dataset.LeRobotV3 {
		t.Fatal("正式写回应发布可复用的完整录制", err)
	}
	for _, name := range []string{"embodied-caption-000001.v1.json", "embodied-caption-000002.v1.json"} {
		raw := f.storage.result.bodies[output.Location.Prefix+"pilas/annotations/"+name]
		assertCaptionManifest(t, raw)
	}
	for key, source := range f.storage.source.bodies {
		name := strings.TrimPrefix(key, f.input.Location.Prefix)
		if !bytes.Equal(f.storage.result.bodies[output.Location.Prefix+name], source) {
			t.Fatal("算子不能修改输入录制原文件")
		}
	}

	rotate = true
	testPath := "/internal/admin" + f.operatorPath()
	stale := decodeExecution(t, keyedConsolePost(f.routes, testPath, f.admin, consoleOrigin, "rotate", f.testBody()), http.StatusAccepted)
	f.process(t)
	assertExecutionFailure(t, decodeExecution(t, accountCall(f.routes, http.MethodGet, testPath+"/"+stale.ID, f.admin, "", ""), http.StatusOK), "NO_ALLOWED_ROUTE")
	_, ready, err := store.NewOperatorVerificationRepository(f.provider).State(t.Context(), domain.WorkspaceID, embodiedcaption.ID, embodiedcaption.Version, operator.ModelConnection)
	if err != nil || ready || calls != 8 {
		t.Fatal("连接轮换应使先前测试失效，不能由旧请求恢复可用状态", err)
	}
	requireStatus(t, call(f.routes, http.MethodPost, workflow, consoleToken, consoleOrigin, "after-rotation", body), http.StatusUnprocessableEntity)
}

// TestEmbodiedCaptionAuthFailure 验证首条或中途鉴权失败都保留阶段、原始索引和安全提示。
func TestEmbodiedCaptionAuthFailure(t *testing.T) {
	cases := []struct {
		name   string
		reject int
	}{
		{name: "first_episode", reject: 1},
		{name: "second_episode", reject: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const privateBody = "upstream-private-response"
			calls := 0
			client := &http.Client{Transport: modelTransport(func(_ *http.Request) (*http.Response, error) {
				calls++
				if calls == tc.reject {
					return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader(privateBody))}, nil
				}
				const content = `{"choices":[{"finish_reason":"stop","message":{"content":"{\"task_description\":\"拿起积木\",\"segments\":[]}"}}]}`
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(content))}, nil
			})}
			f := newExecutionFixtureWithModel(t, client)
			path := "/internal/admin" + f.operatorPath()
			queued := decodeExecution(t, keyedConsolePost(f.routes, path, f.admin, consoleOrigin, "bad-auth", f.testBody()), http.StatusAccepted)
			f.process(t)
			response := accountCall(f.routes, http.MethodGet, path+"/"+queued.ID, f.admin, "", "")
			result := decodeExecution(t, response, http.StatusOK)
			assertExecutionFailure(t, result, "MODEL_REQUEST_REJECTED")
			if calls != tc.reject || result.Failure.RequestID == "" || !strings.Contains(result.Failure.Message, "API Base URL 和 API Key") || strings.Contains(response.Body.String(), privateBody) {
				t.Fatal("鉴权失败必须停止派发，并返回脱敏的鉴权提示和请求编号")
			}
			codes := []execution.TestEventCode{execution.EventAccepted, execution.EventClaimed, execution.EventCheckingAccess, execution.EventReadingInput, execution.EventExecuting}
			for i := 1; i <= tc.reject; i++ {
				codes = append(codes, execution.TestEventCode(operator.DiagnosticClipPreparing), execution.EventModelDispatch, execution.TestEventCode(operator.DiagnosticModelResponse))
				if i < tc.reject {
					codes = append(codes, execution.TestEventCode(operator.DiagnosticAnnotationValidated))
				}
			}
			assertTestEventCodes(t, result, append(codes, execution.EventFailed)...)
			failure := result.Events[len(result.Events)-2]
			if failure.Episode == nil || *failure.Episode != int64(tc.reject-1) || failure.HTTPStatus != http.StatusUnauthorized {
				t.Fatal("失败日志应保留收到 401 的 Episode 索引和 HTTP 状态")
			}
		})
	}
}

// assertEpisodeColor 解码每帧的角标；72 帧均须属于所选 Episode。
func assertEpisodeColor(t *testing.T, clip []byte, red bool) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", "pipe:0", "-an", "-vf", "crop=2:2:22:22", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
	command.Stdin = bytes.NewReader(clip)
	pixels, err := command.Output()
	if err != nil || len(pixels) != 72*2*2*3 {
		t.Fatalf("每段只能包含本 Episode 的 72 帧，实际字节 %d：%v", len(pixels), err)
	}
	for index := 0; index < len(pixels); index += 3 {
		r, b := int(pixels[index]), int(pixels[index+2])
		if red && r-b < 90 || !red && b-r < 90 {
			t.Fatalf("第 %d 帧混入其他 Episode", index/12)
		}
	}
}

// assertCaptionManifest 验证两条运动标注与冻结输入映射，结果中无视频或密钥。
func assertCaptionManifest(t *testing.T, raw []byte) {
	t.Helper()
	var manifest struct {
		Model    string `json:"model"`
		Episodes []struct {
			Index       int    `json:"episode_index"`
			Description string `json:"task_description"`
			Segments    []struct {
				Start float64 `json:"start"`
				End   float64 `json:"end"`
				Skill string  `json:"skill"`
			} `json:"segments"`
		} `json:"episodes"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil || manifest.Model != embodiedcaption.ModelID || len(manifest.Episodes) != 2 {
		t.Fatal("缺少完整的逐 Episode 标注", err)
	}
	for index, episode := range manifest.Episodes {
		if episode.Index != index || episode.Description != []string{"红色积木", "蓝色积木"}[index] || len(episode.Segments) != 1 {
			t.Fatal("标注与 Episode 对应关系错误")
		}
		segment := episode.Segments[0]
		if segment.Start != 1.5 || segment.End != 2 || segment.Skill != "grasp" {
			t.Fatal("动作时段和技能标签未按约定保存")
		}
	}
}
