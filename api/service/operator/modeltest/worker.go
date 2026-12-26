// 本文件调度模型测试；会话、派发和写回各有独立的可恢复检查点。
package modeltest

import (
	"context"
	"log/slog"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
)

const (
	leaseDuration = 6 * time.Minute
	testTimeout   = 90 * time.Second
	writeTimeout  = 4 * time.Minute
)

// Serve 按本地租约逐条处理测试，停止后由下一次启动恢复未结算任务。
func (s *Service) Serve(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.ProcessNext(ctx); err != nil && ctx.Err() == nil {
			slog.Error("模型测试调度未能提交状态")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ProcessNext 处理至多一个测试。关闭进程时保留检查点给下一次领取。
func (s *Service) ProcessNext(ctx context.Context) error {
	run, err := s.repository.Claim(ctx, leaseDuration)
	if err != nil || run == nil {
		return err
	}
	identity, err := s.resolve(ctx, *run)
	if err != nil {
		return s.repository.Finish(ctx, *run, nil, "FORBIDDEN")
	}
	if run.Phase != Writing {
		work, cancel := context.WithTimeout(ctx, testTimeout)
		label, failure, err := s.execute(work, identity, run)
		cancel()
		if err != nil || ctx.Err() != nil {
			return err
		}
		if failure != "" {
			return s.repository.Finish(ctx, *run, nil, failure)
		}
		if err := s.repository.StartWrite(ctx, run, label); err != nil {
			return err
		}
	}
	work, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	output, failure := s.writeOutput(work, identity, *run)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.repository.Finish(auth.WithIdentity(ctx, identity), *run, output, failure)
}
