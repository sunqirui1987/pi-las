// 本文件串行执行独立算子和工作流，单例失败继续其余验收，取消时停止新提交。
package acceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/annotationquality"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/depth"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/precheck"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Simulation 仅供显式模拟验收注入本地测试路由，命令配置不提供模拟开关。
type Simulation struct {
	Transport http.RoundTripper
}

// Run 通过已运行的网关执行真实验收。只有集成测试显式传入隔离传输时才使用模拟服务。
func Run(ctx context.Context, cfg Config, fixture *Simulation, out io.Writer) (result error) {
	var transport http.RoundTripper
	if fixture != nil {
		if fixture.Transport == nil {
			return errors.New("模拟验收必须提供隔离传输")
		}
		transport = fixture.Transport
	}
	s, err := newSuite(cfg, transport, out)
	if err != nil {
		return err
	}
	if fixture != nil {
		s.interval = 100 * time.Millisecond
		fmt.Fprintln(out, "模拟验收 · 独立数据库与云服务替身")
	} else {
		fmt.Fprintln(out, "真实验收 · 将调用模型、LAS 和七牛存储")
	}
	login := struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}{Email: cfg.Email, Password: cfg.Password}
	if err := s.request(ctx, "POST", "auth/login", login, nil, 200); err != nil {
		return fmt.Errorf("登录 %w", err)
	}
	defer func() {
		closing, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.request(closing, "POST", "auth/logout", nil, nil, 204); err != nil {
			result = errors.Join(result, fmt.Errorf("退出验收会话 %w", err))
		}
		s.http.CloseIdleConnections()
	}()
	if err := s.connections(ctx); err != nil {
		return err
	}
	target, err := s.grant(ctx, cfg.Result, storage.Result)
	if err != nil {
		return err
	}
	id, err := s.recording(ctx)
	if err != nil {
		return fmt.Errorf("配置录制 %w", err)
	}
	samples, err := s.preview(ctx, id)
	if err != nil {
		return fmt.Errorf("预览录制 %w", err)
	}
	plan, err := s.catalog(ctx)
	if err != nil {
		return fmt.Errorf("检查目录 %w", err)
	}
	flows, err := s.flows(plan)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "录制 %d 条，独立调用 %d 项，工作流 %d 条\n", len(samples), len(plan.tasks), len(flows))
	for _, task := range plan.tasks {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := task.OperatorID
		var example struct {
			Template string `json:"template_name"`
		}
		if json.Unmarshal(task.Data, &example) == nil && operator.ValidIdentifier(example.Template) {
			name += "/" + example.Template
		}
		fmt.Fprint(out, "算子 ", name, " ")
		s.record(s.task(ctx, task))
	}
	for _, flow := range flows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fmt.Fprint(out, "工作流 ", flow.change.Name, " ")
		s.record(s.workflow(ctx, flow, id, samples, target))
	}
	fmt.Fprintf(out, "汇总 · 通过 %d，失败 %d\n", s.passed, s.failed)
	if s.failed > 0 {
		return errors.New("验收存在失败项，请按回执编号排查")
	}
	return ctx.Err()
}

// record 只打印由验收客户端产生的脱敏诊断。
func (s *suite) record(err error) {
	if err != nil {
		s.failed++
		fmt.Fprintln(s.log, "失败", err)
		return
	}
	s.passed++
	fmt.Fprintln(s.log, "通过")
}

// wait 为轮询留出间隔；超时或中断不代表后台派发已经停止。
func (s *suite) wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(s.interval):
		return nil
	}
}

// task 只受理一次，后续仅凭原平台任务号查询，拒绝空成功回执。
func (s *suite) task(parent context.Context, task operatortask.TaskSubmit) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	defer cancel()
	var accepted operatortask.TaskReceipt
	if err := s.request(ctx, "POST", "operators/submit", task, &accepted, 202); err != nil {
		return fmt.Errorf("受理 %w", err)
	}
	id := accepted.Metadata.ID
	if !operator.ValidIdentifier(id) || accepted.Metadata.Code != "0" {
		return errors.New("算子受理回执无效")
	}
	fmt.Fprint(s.log, id, " ")
	poll := operatortask.TaskPoll{TaskRef: task.TaskRef, ID: id}
	for {
		if err := s.wait(ctx); err != nil {
			return err
		}
		var receipt operatortask.TaskReceipt
		if err := s.request(ctx, "POST", "operators/poll", poll, &receipt, 200); err != nil {
			return fmt.Errorf("查询 %w", err)
		}
		meta := receipt.Metadata
		if meta.ID != id {
			return errors.New("任务编号不一致")
		}
		switch meta.Status {
		case "PENDING", "RUNNING":
			continue
		case "COMPLETED":
			if meta.Code != "0" || !validOutput(task.OperatorID, receipt.Data) {
				return errors.New("算子结果不完整")
			}
			return nil
		default:
			return fmt.Errorf("任务未完成 %s", diagnostic(meta.Code))
		}
	}
}

// validOutput 核对各类业务回执的关键产物，质检判为不合格仍是有效执行。
func validOutput(id string, data json.RawMessage) bool {
	var result struct {
		Summary string `json:"final_summary"`
		Status  string `json:"execution_status"`
		Report  *struct {
			Summary string `json:"summary"`
		} `json:"result"`
		Checks    []json.RawMessage `json:"preset_checks"`
		Artifacts []json.RawMessage `json:"artifacts"`
	}
	if json.Unmarshal(data, &result) != nil {
		return false
	}
	switch id {
	case objects, actions, sop:
		return validSummary(id, result.Summary)
	case precheck.ID:
		return len(result.Checks) > 0
	case depth.ID:
		return len(result.Artifacts) > 0
	case annotationquality.ID:
		return result.Status == "completed" && result.Report != nil && result.Report.Summary != ""
	}
	return false
}

// validSummary 区分未返回结果和模型确认的空数组。
func validSummary(id, text string) bool {
	var result struct {
		Objects     []json.RawMessage `json:"objects"`
		Segments    []json.RawMessage `json:"segments"`
		Description string            `json:"task_description"`
	}
	if json.Unmarshal([]byte(text), &result) != nil {
		return false
	}
	switch id {
	case objects:
		return result.Objects != nil
	case actions:
		return result.Segments != nil && result.Description != ""
	case sop:
		return result.Segments != nil
	}
	return false
}
