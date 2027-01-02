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
		// 模板必须是可解析的单个对象，字段名和内层回执保持一致。
		_, section, ok := strings.Cut(call.Prompt, "【输出格式】")
		lines := strings.Split(section, "\n")
		if !ok || len(lines) < 2 || !json.Valid([]byte(lines[1])) {
			t.Fatal("缺少结构化输出模板")
		}
		var example, format map[string]json.RawMessage
		if json.Unmarshal([]byte(reply.Summary), &example) != nil || json.Unmarshal([]byte(lines[1]), &format) != nil || len(example) != len(format) {
			t.Fatal("模板和算子回执的字段不一致")
		}
		for key := range example {
			if _, ok := format[key]; !ok {
				t.Fatalf("输出模板缺少字段 %q", key)
			}
		}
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

// TestActionLanguagePolicy 确认模型收到中文要求，回执保留本次推理的原始用词和显式技能标签。
func TestActionLanguagePolicy(t *testing.T) {
	for _, tc := range []struct{ vocabulary, summary string }{
		{"", `{"task_description":"操作者转动阀门","segments":[{"start":0,"end":2,"skill":"旋转","description":"阀柄向右转动","subtask":"向右转动阀柄"}]}`},
		{"技能词表：Align_J7", `{"task_description":"操作者对齐两条刻线","segments":[{"start":1,"end":3,"skill":"Align_J7","description":"两条刻线重合","subtask":"对齐刻线"}]}`},
	} {
		model := inferenceFunc(func(ctx context.Context, call embodiedcaption.InferenceCall) (embodiedcaption.InferenceResult, error) {
			for _, want := range []string{"task_description", "简体中文", "简短中文动词", "subtask", "description", tc.vocabulary} {
				if !strings.Contains(call.Prompt, want) {
					t.Fatalf("模型指令缺少 %q", want)
				}
			}
			if err := call.BeforeDispatch(ctx); err != nil {
				return embodiedcaption.InferenceResult{}, err
			}
			return embodiedcaption.InferenceResult{Summary: tc.summary}, nil
		})
		input, err := json.Marshal(map[string]string{"model_name": "fixture-model", "prompt_context": tc.vocabulary})
		if err != nil {
			t.Fatal(err)
		}
		got, err := actiontimeline.NewTask(model, nil).Submit(t.Context(), operator.TaskCall{
			Input: input, EpisodeClip: []byte("fixture"), ClipSeconds: 4,
			BeforeDispatch: func(context.Context) error { return nil },
		})
		var result embodiedcaption.InferenceResult
		if err != nil || json.Unmarshal(got.Output, &result) != nil || result.Summary != tc.summary {
			t.Fatalf("动作回执与模型输出不一致：%v, %s", err, got.Output)
		}
	}
}
