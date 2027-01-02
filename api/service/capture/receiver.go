// 本文件负责网关订阅的生命周期。计划只领取一次，进程中断后绝不将新时间段拼接到旧录制。
package capture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/capture/ros2"
)

// ReceiverStore 只为受托进程提供领取与检查点维护能力。
type ReceiverStore interface {
	// ClaimReceiver 持久化派发标记后返回待启动计划。
	ClaimReceiver(context.Context) (entity.Capture, error)
	// RefreshReceiver 只有租约有效且用户启用时才返回最新状态。
	RefreshReceiver(context.Context, entity.Capture) (string, error)
	// FailReceiver 按当前状态结算进程故障。
	FailReceiver(context.Context, entity.Capture, string) (bool, error)
	// ReapReceivers 仅回收已失联的进程。
	ReapReceivers(context.Context) ([]entity.Capture, error)
}

// Transactions 将单次事件写入放在与设备 API 相同的事务边界。
type Transactions interface {
	// Transaction 只在回调全部成功后提交。
	Transaction(context.Context, func(context.Context) error) error
}

// Receiver 控制并发进程与网关停机边界。
type Receiver struct {
	store   ReceiverStore
	service *Service
	db      Transactions
	process *ros2.Process
}

// NewReceiver 注入进程和数据库依赖，不提前启动。
func NewReceiver(store ReceiverStore, service *Service, db Transactions, process *ros2.Process) *Receiver {
	return &Receiver{store: store, service: service, db: db, process: process}
}

// Serve 每个网关最多同时启动两个接收器，关闭时先停止派发，再等待子进程回收。
func (r *Receiver) Serve(ctx context.Context) {
	var running sync.WaitGroup
	defer running.Wait()
	slots := make(chan struct{}, 2)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.reap(ctx)
			if len(slots) == cap(slots) {
				continue
			}
			row, err := r.store.ClaimReceiver(ctx)
			if err != nil {
				logging.FromContext(ctx).LogAttrs(ctx, slog.LevelError, "receiver.claim_failed", logging.ErrorAttrs(err)...)
				continue
			}
			if row.ID == "" {
				continue
			}
			slots <- struct{}{}
			running.Go(func() {
				defer func() {
					<-slots
				}()
				r.run(ctx, row)
			})
		}
	}
}

// reap 遇到过期租约只结算错误，不重复启动可能已经产生数据的进程。
func (r *Receiver) reap(ctx context.Context) {
	rows, err := r.store.ReapReceivers(ctx)
	logger := logging.FromContext(ctx)
	if err != nil {
		logger.LogAttrs(ctx, slog.LevelError, "receiver.recovery_failed", logging.ErrorAttrs(err)...)
		return
	}
	for _, row := range rows {
		logger.WarnContext(ctx, "receiver.interrupted", "recording_id", row.ID)
	}
}

// run 仅根据已提交计划构造内部设备身份，未收到结束清单的正常退出进程也不能视为封存。
func (r *Receiver) run(ctx context.Context, row entity.Capture) {
	logger := logging.FromContext(ctx).With("recording_id", row.ID)
	logger.InfoContext(ctx, "receiver.launching")
	reason, err := r.receive(ctx, row)
	if err == nil {
		logger.InfoContext(ctx, "receiver.sealed")
		return
	}
	if ctx.Err() != nil {
		reason = "INTERRUPTED"
	}
	settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	failure := receiverFailure(reason, err)
	changed, failErr := r.store.FailReceiver(settle, row, failure)
	if failErr != nil {
		logger.LogAttrs(settle, slog.LevelError, "receiver.settlement_failed", logging.ErrorAttrs(failErr)...)
		return
	}
	if reason == "EMPTY_TOPIC" || reason == "MESSAGE_SIZE" {
		logger.WarnContext(settle, "receiver.exited", "reason", reason, "updated", changed)
		return
	}
	code, _, _ := strings.Cut(failure, "|")
	logger.With("reason", code, "updated", changed).LogAttrs(settle, slog.LevelWarn, "receiver.exited", logging.ErrorAttrs(err)...)
}

// receiverFailure 仅保留可向成员公开的业务诊断，禁止透传子进程、存储或网络错误原文。
func receiverFailure(reason string, err error) string {
	if reason != "REJECTED" {
		return reason
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "SEAL_TIMEOUT"
	}
	var problem *domain.Error
	if !errors.As(err, &problem) {
		return reason
	}
	switch problem.Code {
	case "INVALID_SAMPLE", "DATASET_LIMIT":
		return problem.Code + "|" + problem.Message
	case "STORAGE_UNAVAILABLE", "NO_ALLOWED_ROUTE", "PARTS_MISSING":
		return problem.Code
	default:
		return reason
	}
}

// receive 有限时运行。每次提交均复核设备身份与持久化状态，停止后允许排空已经接收的数据。
func (r *Receiver) receive(ctx context.Context, row entity.Capture) (string, error) {
	var request plan
	// 仅派发当前订阅协议，拒绝带有额外进程参数的待执行计划。
	decoder := json.NewDecoder(bytes.NewReader(row.Plan))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return "REJECTED", err
	}
	ctx = auth.WithIdentity(ctx, auth.Identity{Kind: auth.Device, Subject: row.ID, WorkspaceID: row.WorkspaceID})
	ctx, cancel := context.WithTimeout(ctx, time.Duration(request.Seconds+150)*time.Second)
	defer cancel()
	sealed := false
	refresh := func(ctx context.Context) (bool, error) {
		state, err := r.store.RefreshReceiver(ctx, row)
		return state == "STOPPING", err
	}
	accept := func(ctx context.Context, data []byte) error {
		state, err := r.apply(ctx, data)
		if err != nil {
			return err
		}
		if state == "SEALED" {
			sealed = true
		}
		return nil
	}
	reason, err := r.process.Run(ctx, row.ID, row.Plan, refresh, accept)
	if sealed {
		return "", nil
	}
	if err == nil {
		return "INTERRUPTED", errors.New("订阅进程未提交结束清单")
	}
	return reason, err
}

// apply 复用设备 API 的分片解析和校验，事务中只写入已经验证的原件。
func (r *Receiver) apply(ctx context.Context, data []byte) (string, error) {
	var header Header
	if err := json.Unmarshal(data, &header); err != nil {
		return "", err
	}
	var event any
	switch header.Op {
	case "begin":
		event = &Begin{}
	case "part":
		event = &Part{}
	case "finish":
		event = &Finish{}
	default:
		return "", invalid("op", "接收进程事件无效")
	}
	if err := json.Unmarshal(data, event); err != nil {
		return "", err
	}
	var prepared Prepared
	if part, ok := event.(*Part); ok {
		var err error
		prepared, err = r.service.PreparePart(ctx, *part)
		if err != nil {
			return "", err
		}
	}
	if finish, ok := event.(*Finish); ok {
		var err error
		prepared, err = r.service.PrepareFinish(ctx, *finish)
		if err != nil {
			return "", err
		}
	}
	var reply Reply
	err := r.db.Transaction(ctx, func(tx context.Context) error {
		var err error
		reply, err = r.service.Apply(tx, header, event, prepared)
		return err
	})
	if err == nil && header.Op == "begin" {
		logging.FromContext(ctx).InfoContext(ctx, "receiver.subscribed", "recording_id", header.CaptureID)
	}
	return reply.State, err
}
