// 本文件验证共享媒体与输出规则适用于不同的推理实现。
package embodiedcaption_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/actiontimeline"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/annotationquality"
)

// fixtureResolver 返回固定解析结果，不访问网络。
type fixtureResolver []netip.Addr

// LookupNetIP 返回测试预设的解析结果。
func (r fixtureResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return r, nil
}

// inferenceFunc 用本地函数替代具体模型协议。
type inferenceFunc func(context.Context, embodiedcaption.InferenceCall) (embodiedcaption.InferenceResult, error)

// Infer 按用例模拟模型响应，不进行任何网络操作。
func (f inferenceFunc) Infer(ctx context.Context, call embodiedcaption.InferenceCall) (embodiedcaption.InferenceResult, error) {
	return f(ctx, call)
}

// TestSharedVideoRules 验证替换推理实现后仍拒绝私网解析和越界结果。
func TestSharedVideoRules(t *testing.T) {
	const url = "https://video.example.test/sample.mp4?signature=fixture"
	const payload = `{"video_url":"` + url + `","model_name":"fixture-model","end":3}`
	publicIP := netip.MustParseAddr("8.8.8.8")
	privateIP := netip.MustParseAddr("10.20.30.40")
	for _, test := range []struct {
		name     string
		resolver fixtureResolver
		duration float64
		code     string
		sent     bool
	}{
		{name: "混合公网和私网地址", resolver: fixtureResolver{publicIP, privateIP}, code: "NO_ALLOWED_ROUTE"},
		{name: "请求区间超过已知时长", resolver: fixtureResolver{publicIP}, duration: 2, code: "OPERATOR_OUTPUT_INVALID", sent: true},
		{name: "接受合法标注", resolver: fixtureResolver{publicIP}, duration: 4, sent: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			model := inferenceFunc(func(ctx context.Context, call embodiedcaption.InferenceCall) (embodiedcaption.InferenceResult, error) {
				calls++
				if call.Video.VideoURL != url {
					t.Fatal("推理实现未收到原始链接")
				}
				if err := call.BeforeDispatch(ctx); err != nil {
					return embodiedcaption.InferenceResult{}, err
				}
				return embodiedcaption.InferenceResult{
					Summary:       `{"task_description":"无可见动作","segments":[]}`,
					VideoDuration: &test.duration,
				}, nil
			})
			dispatched := false
			result, err := actiontimeline.NewTask(model, test.resolver).Submit(t.Context(), operator.TaskCall{
				Input: json.RawMessage(payload),
				BeforeDispatch: func(context.Context) error {
					dispatched = true
					return nil
				},
			})
			if calls > 1 || (calls == 1) != test.sent || dispatched != test.sent {
				t.Fatal("任务未在预期的媒体检查与派发边界结束")
			}
			if test.code == "" {
				if err != nil || !json.Valid(result.Output) {
					t.Fatalf("合法标注未提交：%v", err)
				}
				return
			}
			var problem *domain.Error
			if !errors.As(err, &problem) || problem.Code != test.code || errors.Is(err, operator.ErrDispatchFinal) != test.sent || len(result.Output) != 0 {
				t.Fatalf("失败分类或输出不正确：%v", err)
			}
		})
	}
}

// TestVideoExamplePairs 用发布的输出代替模型响应，让成对样例经过实际场景校验。
func TestVideoExamplePairs(t *testing.T) {
	var reply embodiedcaption.InferenceResult
	model := inferenceFunc(func(ctx context.Context, call embodiedcaption.InferenceCall) (embodiedcaption.InferenceResult, error) {
		return reply, call.BeforeDispatch(ctx)
	})
	resolver := fixtureResolver{netip.MustParseAddr("8.8.8.8")}
	for _, entry := range builtin.Tasks(model, resolver, nil) {
		if !entry.Definition.EpisodeVideo {
			continue
		}
		def, err := entry.Definition.WithExampleModel("offline")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(def.ExampleOutput, &reply); err != nil {
			t.Fatal(err)
		}
		result, err := entry.Implementation.Submit(t.Context(), operator.TaskCall{
			Input: def.ExampleInput,
			BeforeDispatch: func(context.Context) error {
				return nil
			},
		})
		if err != nil || string(result.Output) != string(def.ExampleOutput) {
			t.Fatalf("%s 示例输入与场景输出不匹配：%v", def.ID, err)
		}
	}
}

// TestAuditClipDuration 取片索引是工作流的时间依据，不能因模型时长近似而凭空增加质检问题。
func TestAuditClipDuration(t *testing.T) {
	model := inferenceFunc(func(ctx context.Context, call embodiedcaption.InferenceCall) (embodiedcaption.InferenceResult, error) {
		seconds := 7.9
		return embodiedcaption.InferenceResult{VideoDuration: &seconds, Summary: `{"reviews":[{"index":1,"verdict":"PASS","issues":[],"evidence":"移动夹爪"}]}`}, call.BeforeDispatch(ctx)
	})
	task := annotationquality.NewTask(model, nil)
	result, err := task.Submit(t.Context(), operator.TaskCall{
		Input:       []byte(`{"model_name":"fixture","template_name":"action_timeline","inputs":{"annotation_format":"segment_list","annotation":[{"start":0,"end":8,"description":"移动夹爪"}]}}`),
		EpisodeClip: []byte("clip"), ClipSeconds: 8, BeforeDispatch: func(context.Context) error { return nil },
	})
	if err != nil || !strings.Contains(string(result.Output), `"verdict":"PASS"`) || strings.Contains(string(result.Output), "boundary_end") {
		t.Fatal("模型近似时长覆盖了本条录制的结束时间", err)
	}
}
