// 本文件负责快速交付的单并发领取、临时文件隔离和校验结果发布。
package dataset

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

const maxPackageBytes = 128 << 20

// releaseSourcePath 限制历史交付恢复时可读取的本地相对路径。
var releaseSourcePath = regexp.MustCompile("^(meta/(info|stats)[.]json|meta/tasks[.]parquet|(meta/episodes|data)/chunk-[0-9]{3,9}/file-[0-9]{3,9}[.]parquet|videos/[A-Za-z0-9_.-]{1,128}/chunk-[0-9]{3,9}/file-[0-9]{3,9}[.]mp4)$")

// releaseTool 仅执行随网关发布的离线工具，不加载源目录中的代码。
//
//go:embed release.py
var releaseTool string

// Serve 每个网关串行处理小批次，退出时中止本地工具并保留租约供恢复。
func (s *ReleaseService) Serve(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.ProcessNext(ctx); err != nil && ctx.Err() == nil {
				slog.Error("快速交付领取或状态提交失败")
			}
		}
	}
}

// ProcessNext 只发布持有有效租约的结果，意外退出后从不可变原件重算。
func (s *ReleaseService) ProcessNext(ctx context.Context) error {
	row, err := s.jobs.ClaimRelease(ctx)
	if err != nil || row == nil {
		return err
	}
	work, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if err := s.process(work, row); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		row.Status = "FAILED"
	} else if row.Status == "RUNNING" {
		row.Status = "READY"
	}
	return s.jobs.SaveRelease(ctx, *row)
}

// process 使用共享后台身份重新检查自动化读取授权，不冒用成员登录态。
func (s *ReleaseService) process(ctx context.Context, row *entity.Release) error {
	if row.Project != domain.WorkspaceID {
		return domain.Problem("FORBIDDEN", "dataset_id", "不能执行旧个人交付任务")
	}
	plan, err := workflow.ReadDeliveryPlan(row.Plan)
	if err != nil {
		return err
	}
	ctx = auth.WithIdentity(ctx, auth.Identity{
		ProjectID: domain.WorkspaceID,
		Kind:      auth.ProjectToken,
		Actions:   []string{authz.ReadDataset},
	})
	item, err := s.datasets.Detail(ctx, row.DatasetID)
	if err != nil {
		return err
	}
	var objects []kodo.Object
	if err := json.Unmarshal(row.Sources, &objects); err != nil {
		return err
	}
	members, err := scanEpisodes(ctx, s.datasets.storage, row.Project, item.Location, objects)
	if err != nil {
		return err
	}
	if len(members) == 0 {
		return invalidDataset("空录制")
	}
	root, err := os.MkdirTemp("", "pilas-release-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(root); err != nil {
			slog.Warn("清理快速交付临时目录失败")
		}
	}()
	for _, obj := range objects {
		name, ok := strings.CutPrefix(obj.Key, item.Location.Prefix)
		if !ok || !fs.ValidPath(name) || !releaseSourcePath.MatchString(name) {
			return invalidDataset("不允许的源对象")
		}
		body, err := s.datasets.storage.ReadSmall(ctx, row.Project, item.Location, obj, 64<<20)
		if err != nil {
			return err
		}
		path := filepath.Join(root, "source", name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, body, 0600); err != nil {
			return err
		}
	}
	manifest, err := json.Marshal(members)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "members.json"), manifest, 0600); err != nil {
		return err
	}
	progress := func(stage string) error {
		row.Stage = stage
		return s.jobs.SaveRelease(ctx, *row)
	}
	if err := prepareDelivery(ctx, root, row, plan, progress); err != nil {
		return err
	}
	if row.Status != "RUNNING" {
		return nil
	}
	report, err := os.ReadFile(filepath.Join(root, "report.json"))
	if err != nil || !json.Valid(report) {
		return invalidDataset("缺少校验报告")
	}
	if err := progress("STORE"); err != nil {
		return err
	}
	path := filepath.Join(root, "release.tar")
	info, err := os.Stat(path)
	if err != nil || info.Size() <= 0 || info.Size() > maxPackageBytes {
		return invalidDataset("交付包大小无效")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	loc := outputLocation(item.Location)
	obj, err := s.writer.Put(ctx, row.Project, loc, loc.Prefix+row.Lease+".tar", body)
	if err != nil {
		return err
	}
	confirmed, err := s.datasets.storage.ReadSmall(ctx, row.Project, loc, obj, maxPackageBytes)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(body)
	if sha256.Sum256(confirmed) != digest {
		return invalidDataset("写回校验失败")
	}
	row.Artifact, err = json.Marshal(obj)
	if err != nil {
		return err
	}
	row.Report = report
	row.Digest = fmt.Sprintf("%x", digest)
	return nil
}

// runReleaseTool 屏蔽继承的凭证、用户包和远端数据源；可选回调只接收固定阶段名。
func runReleaseTool(ctx context.Context, root string, progress func(string) error, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	command := append([]string{"-I", "-c", releaseTool}, args...)
	cmd := exec.CommandContext(ctx, "python3", command...)
	cmd.Dir = root
	cmd.Env = []string{
		"HOME=" + root,
		"TMPDIR=" + root,
		"PATH=" + os.Getenv("PATH"),
		"HF_HUB_OFFLINE=1",
		"HF_DATASETS_OFFLINE=1",
		"OMP_NUM_THREADS=1",
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(out)
	verified := false
	for scanner.Scan() {
		switch scanner.Text() {
		case "NORMALIZE", "QUALITY", "MASK", "FEATURES", "ACCEPT", "VERIFY":
			if progress == nil {
				continue
			}
			if err := progress(scanner.Text()); err != nil {
				cancel()
				return errors.Join(err, cmd.Wait())
			}
		case "VERIFIED", "ASSESSED":
			verified = true
		}
	}
	if scanner.Err() != nil {
		cancel()
	}
	if err := cmd.Wait(); err != nil || !verified {
		return errors.New("离线处理或 SDK 校验未通过")
	}
	return scanner.Err()
}
