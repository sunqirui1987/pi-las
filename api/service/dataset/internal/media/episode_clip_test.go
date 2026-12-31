// 本文件验证视频预览的时间边界，以及外部进程失败时的错误分类和脱敏。
package media

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
)

// TestClipWindowBounds 允许恰好两分钟的片段，越界时区分时间格式错误与片段超长。
func TestClipWindowBounds(t *testing.T) {
	if err := ValidateClipWindow(lerobot.CameraSegment{From: 1, To: 121}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		from float64
		to   float64
		code string
	}{
		{math.NaN(), 2, "VIDEO_INVALID"},
		{-1, 2, "VIDEO_INVALID"},
		{2, 2, "VIDEO_INVALID"},
		{86400, 86401, "VIDEO_INVALID"},
		{1, 121.01, "VIDEO_TOO_LONG"},
	} {
		err := ValidateClipWindow(lerobot.CameraSegment{From: tc.from, To: tc.to})
		var problem *domain.Error
		if !errors.As(err, &problem) || problem.Code != tc.code {
			t.Fatalf("片段 %v 未返回预期错误", tc)
		}
	}
}

// TestClipFailures 用可控的子进程模拟运行故障，日志只应包含失败阶段和安全原因。
func TestClipFailures(t *testing.T) {
	camera := lerobot.CameraSegment{To: 1}
	const sample = "private-media"
	for _, tc := range []struct {
		name       string
		script     string
		code       string
		diagnostic string
	}{
		{"未安装", "", "VIDEO_UNAVAILABLE", "find_executable"},
		{"解码失败", "echo private-media >&2\nexit 17", "VIDEO_INVALID", `"exit_code":17`},
		{"未输出", "exit 0", "VIDEO_INVALID", "stat_extracted_clip"},
		{"取消", "exit 0", "CANCELED", "canceled"},
		{"目录不可用", "exit 0", "VIDEO_INVALID", "create_clip_workspace"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			if tc.script != "" {
				if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte("#!/bin/sh\n"+tc.script+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.code == "CANCELED" {
				cancel()
			}
			if tc.diagnostic == "create_clip_workspace" {
				t.Setenv("TMPDIR", filepath.Join(bin, "missing"))
			}
			clip, err := ExtractEpisodeClip(ctx, []byte(sample), camera)
			if clip != nil || err == nil {
				t.Fatal("解码失败仍返回了片段")
			}
			var log strings.Builder
			logging.New(&log).LogAttrs(t.Context(), slog.LevelError, "clip", logging.ErrorAttrs(err)...)
			line := log.String()
			if !strings.Contains(line, tc.code) || !strings.Contains(line, tc.diagnostic) {
				t.Fatal("缺少错误码或进程诊断")
			}
			if strings.Contains(line, bin) || strings.Contains(line, sample) {
				t.Fatal("诊断包含私有路径或样本")
			}
		})
	}
}
