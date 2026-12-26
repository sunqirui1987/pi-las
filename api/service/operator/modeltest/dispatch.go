// 本文件通过持久化检查点限制媒体外发，恢复时只续查原会话。
package modeltest

import (
	"context"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

const (
	// Pending 表示没有外发。
	Pending = "PENDING"
	// Creating 表示已经预约创建会话，未知时禁止再次创建。
	Creating = "CREATING"
	// Bound 表示已保存远端会话，尚未发送样本。
	Bound = "BOUND"
	// Sending 表示已经预约发送，只能查询原会话。
	Sending = "SENDING"
	// Posted 表示已持久化上游确认的用户消息标识。
	Posted = "POSTED"
)

const pollInterval = 2 * time.Second

// execute 恢复创建与发送时，只用原会话查询未知结果，不重新派发。
func (s *Service) execute(ctx context.Context, identity auth.Identity, run *entity.ModelTestRun) (string, string, error) {
	if run.Phase == Creating {
		return "", unknownResult, nil
	}
	ctx = auth.WithIdentity(ctx, identity)
	config, err := s.invocation(ctx, identity, run.OperatorID, run.Version)
	if err != nil {
		return "", unavailable, nil
	}
	var images [][]byte
	if run.Phase == Pending || run.Phase == Bound {
		request := writeRequest(*run)
		if _, err := s.data.CheckWrite(ctx, run.Project, request); err != nil {
			return "", failureCode(err, writeFailure), nil
		}
		images, err = s.prepareEvidence(ctx, identity, *run)
		if err != nil {
			return "", failureCode(err, "TEST_EVIDENCE_UNAVAILABLE"), nil
		}
	}
	client, revision, err := s.connect(ctx, config)
	if err != nil || revision == "" || run.ConnectionRevision != "" && run.ConnectionRevision != revision {
		if run.Phase == Sending || run.Phase == Posted {
			return "", unknownResult, nil
		}
		return "", unavailable, nil
	}
	if run.Phase == Pending {
		if err := s.repository.StartCreate(ctx, run, revision); err != nil {
			return "", "", err
		}
		session, err := client.CreateTest(ctx, config.Prompt)
		if err != nil || session == "" {
			return "", unknownResult, nil
		}
		if err := s.repository.Bind(ctx, run, session); err != nil {
			return "", "", err
		}
	}
	if run.Phase == Bound {
		if _, err := s.resolve(ctx, *run); err != nil {
			return "", "FORBIDDEN", nil
		}
		if err := s.recheckInput(ctx, identity, *run); err != nil {
			return "", failureCode(err, "TEST_EVIDENCE_UNAVAILABLE"), nil
		}
		// 创建会话后核对端点以及源与目标授权，撤销后不能发送已经缓存在内存里的画面。
		if _, err := s.data.CheckWrite(ctx, run.Project, writeRequest(*run)); err != nil {
			return "", failureCode(err, writeFailure), nil
		}
		client, revision, err = s.connect(ctx, config)
		if err != nil || revision != run.ConnectionRevision {
			return "", unavailable, nil
		}
		if err := s.repository.StartSend(ctx, run); err != nil {
			return "", "", err
		}
		message, err := client.SendEvidence(ctx, run.SessionID, images)
		if err == nil && message != "" {
			if err := s.repository.SaveMessage(ctx, run, message); err != nil {
				return "", "", err
			}
		}
	}
	return s.awaitResult(ctx, *run, client)
}

// prepareEvidence 读取选中相机的 JPEG，不向上游传递轨迹、对象地址或其它机位。
func (s *Service) prepareEvidence(ctx context.Context, identity auth.Identity, run entity.ModelTestRun) ([][]byte, error) {
	result, err := s.source(ctx, identity, run.DatasetID)
	if err != nil {
		return nil, err
	}
	video, err := s.data.ReadEvidence(ctx, selectionFor(run), run.SnapshotID, result)
	if err != nil {
		return nil, err
	}
	images := make([][]byte, 0, len(video.Frames))
	for _, frame := range video.Frames {
		images = append(images, frame.JPEG)
	}
	if len(images) == 0 {
		return nil, testFailure("TEST_EVIDENCE_UNAVAILABLE")
	}
	return images, nil
}

// recheckInput 在准备画面后、预约派发前再次验证固定输入。
func (s *Service) recheckInput(ctx context.Context, identity auth.Identity, run entity.ModelTestRun) error {
	source, err := s.source(ctx, identity, run.DatasetID)
	if err != nil {
		return err
	}
	return s.data.CheckInput(ctx, selectionFor(run), run.SnapshotID, source)
}

// awaitResult 只查询原测试会话；轮询超时或无法确认投递时禁止重发。
func (s *Service) awaitResult(ctx context.Context, run entity.ModelTestRun, client Upstream) (string, string, error) {
	if run.SessionID == "" || run.Phase != Sending && run.Phase != Posted {
		return "", unknownResult, nil
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if _, err := s.resolve(ctx, run); err != nil {
			return "", "FORBIDDEN", nil
		}
		label, complete, err := client.TestEvents(ctx, run.SessionID, run.MessageID)
		if complete {
			if err != nil {
				return "", TerminalResultProblem(err).Code, nil
			}
			if !validLabel(label) {
				return "", invalidResult, nil
			}
			return label, "", nil
		}
		select {
		case <-ctx.Done():
			return "", unknownResult, nil
		case <-ticker.C:
		}
	}
	return "", unknownResult, nil
}
