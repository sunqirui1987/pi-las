// 本文件提供发布级只读授权和分片访问。网关仅交付字节，不运行模型。
package training

import (
	"archive/zip"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// examples 仅包含随发行版审阅过的本地脚本，不把用户输入插入代码。
//
//go:embed examples/*.py examples/README.md
var examples embed.FS

var planID = regexp.MustCompile("^train_[a-f0-9]{32}$")

// Bind 在回执事务内校验本人发布及有效工作台 Key。空字符串仅解除本次关联。
func (s *TrainingService) Bind(ctx context.Context, id, keyID string) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if !planID.MatchString(id) {
		return domain.Problem("INVALID_INPUT", "plan_id", "发布编号无效")
	}
	plans, err := s.Plans(ctx, id)
	if err != nil {
		return err
	}
	if plans[0].Version != 2 {
		return domain.Problem("INVALID_INPUT", "plan_id", "此记录没有固化训练索引，请重新发布")
	}
	if keyID != "" {
		if err := auth.CheckKey(ctx, s.keys, actor, keyID); err != nil {
			return err
		}
	}
	return s.repository.Bind(ctx, actor, id, keyID)
}

// Delete 撤销后续分片请求。训练机已经收到的本地文件由成员自行管理。
func (s *TrainingService) Delete(ctx context.Context, id string) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if !planID.MatchString(id) {
		return domain.Problem("INVALID_INPUT", "plan_id", "发布编号无效")
	}
	return s.repository.Delete(ctx, actor, id)
}

// Read 解析授权范围内的固定输入，最多同时准备两份有界分片，传输结束后释放名额。
func (s *TrainingService) Read(ctx context.Context, id, alias, part string, send func([]byte)) (err error) {
	actor, err := auth.RequireAPIKey(ctx)
	if err != nil {
		return err
	}
	single := alias == "manifest" || alias == "kit"
	if !planID.MatchString(id) || single != (part == "") {
		return domain.Problem("NOT_FOUND", "plan_id", "未找到发布资源")
	}
	logger := logging.FromContext(ctx).With("plan_id", id)
	defer func() {
		if err != nil {
			logger.LogAttrs(ctx, slog.LevelWarn, "training.read_failed", logging.ErrorAttrs(err)...)
		}
	}()
	select {
	case s.slots <- struct{}{}:
		defer func() {
			<-s.slots
		}()
	case <-ctx.Done():
		return ctx.Err()
	}
	// 排队后重新校验关联，避免版本已删除或换绑后仍基于缓存放行。
	if _, err = s.keys.ResolveToken(ctx, actor.Subject, actor.WorkspaceID); err != nil {
		return err
	}
	plan, owner, err := s.repository.Published(ctx, actor, id)
	if err != nil {
		return err
	}
	if plan.ID != id || plan.Version != 2 {
		return domain.Problem("NOT_FOUND", "plan_id", "未找到发布资源")
	}
	publisher, err := s.members.ResolveWorkspace(ctx, owner, actor.WorkspaceID)
	if err != nil {
		return err
	}
	// 授权只委托给仍启用的发布人，外层审计继续保留实际 Key 身份。
	publisher.Admin = false
	access := auth.WithIdentity(ctx, publisher)
	// 计划参数由回执事务固定。云端存档在清单、套件和索引请求时逐字核对，分片只复核授权根。
	if plan.File.ObjectKey != "" {
		if err := s.verifyArchive(access, actor.WorkspaceID, plan, single || part == "index"); err != nil {
			return err
		}
	}
	var body []byte
	switch alias {
	case "manifest":
		body, err = json.Marshal(plan)
	case "kit":
		var output bytes.Buffer
		err = writeKit(&output, plan)
		body = output.Bytes()
	default:
		body, err = s.readSource(access, plan, alias, part)
	}
	if err != nil {
		return err
	}
	logger.InfoContext(ctx, "training.read_verified", "bytes", len(body), "index", part == "index")
	send(body)
	return nil
}

// verifyArchive 按登记的修订验证七牛存档，不重建选集，不把发布编号、授权或发布时间纳入复用键。
func (s *TrainingService) verifyArchive(ctx context.Context, workspace string, plan Plan, content bool) error {
	if !content {
		root := storage.Location{ConnectionID: plan.File.ConnectionID, Bucket: plan.File.Bucket, Prefix: plan.File.Prefix}
		return s.cloud.CheckResultRoot(ctx, workspace, root)
	}
	manifest, err := cloudfile.Read(ctx, s.cloud, workspace, plan.File)
	if err != nil {
		return err
	}
	plan.ID = ""
	plan.CreatedAt = time.Time{}
	body, err := json.Marshal(plan)
	if err != nil || !bytes.Equal(manifest, body) {
		return domain.Problem("CONFLICT", "manifest", "训练发布清单不一致")
	}
	return nil
}

// readSource 每次请求索引都复查全来源。分片命中内存索引时仍核对登记、操作人和对象修订。
func (s *TrainingService) readSource(ctx context.Context, plan Plan, alias, part string) ([]byte, error) {
	for _, src := range plan.Sources {
		if src.Alias != alias {
			continue
		}
		key := plan.ID + "/" + src.Alias
		s.mu.Lock()
		index := s.indexes[key]
		s.mu.Unlock()
		if part == "index" || index == nil {
			current, err := s.datasets.TrainingIndex(ctx, src.ID, src.Revision, src.Labels)
			if err != nil {
				return nil, err
			}
			if err := s.attachLabels(ctx, plan, src, current); err != nil {
				return nil, err
			}
			index = current
			s.mu.Lock()
			if len(s.indexes) >= 8 {
				clear(s.indexes)
			}
			s.indexes[key] = index
			s.mu.Unlock()
		}
		if part == "index" {
			return json.Marshal(index)
		}
		return s.datasets.TrainingShard(ctx, src.ID, index, part)
	}
	return nil, domain.Problem("NOT_FOUND", "alias", "发布不包含该来源")
}

// attachLabels 只补充相同修订的其他版本标注，动作轨道按来源保留，不产生第二份监督样本。
func (s *TrainingService) attachLabels(ctx context.Context, plan Plan, src Source, index *dataset.TrainingIndex) error {
	for i := range index.Episodes {
		row := &index.Episodes[i]
		if len(row.Sample.Episode.ActionSegments) > 0 || row.Sample.TimelineCleared {
			row.TimelineSource = src.Alias
		}
	}
	related := make(map[string]bool)
	for _, group := range plan.Overlaps {
		if len(group.Aliases) > 0 && group.Aliases[0] == src.Alias {
			for _, alias := range group.Aliases[1:] {
				related[alias] = true
			}
		}
	}
	if len(related) == 0 {
		return nil
	}
	positions := make(map[string]int)
	for i, row := range index.Episodes {
		positions[row.Sample.ID] = i
	}
	for _, other := range plan.Sources {
		if !related[other.Alias] {
			continue
		}
		labels, err := s.datasets.TrainingIndex(ctx, other.ID, other.Revision, other.Labels)
		if err != nil {
			return err
		}
		for _, entry := range labels.Episodes {
			i, found := positions[entry.Sample.ID]
			if !found {
				continue
			}
			row := &index.Episodes[i]
			if entry.Sample.Revision != row.Sample.Revision {
				return domain.Problem("INPUT_REVISION_CHANGED", "revision", "标注来源修订发生了变化")
			}
			row.ReviewRequired = row.ReviewRequired || entry.ReviewRequired
			choice := plan.TimelineChoices[row.Sample.ID]
			if choice == other.Alias {
				// 显式选择涉及主轨标识及其标注正文，两者必须来自同一份样本。
				row.Supplements = append(row.Supplements, dataset.TrainingLabel{Alias: src.Alias, Sample: row.Sample})
				row.Sample = entry.Sample
				row.TimelineSource = other.Alias
				continue
			}
			row.Supplements = append(row.Supplements, dataset.TrainingLabel{Alias: other.Alias, Sample: entry.Sample})
			if choice == "" && row.TimelineSource == "" && (entry.Sample.TimelineCleared || len(entry.Sample.Episode.ActionSegments) > 0) {
				row.Sample.TimelineCleared = entry.Sample.TimelineCleared
				row.TimelineSource = other.Alias
				row.Sample.Episode.ActionSegments = slices.Clone(entry.Sample.Episode.ActionSegments)
			}
		}
	}
	return nil
}

// writeKit 按模板附带可独立运行的数据检查和模型接入示例。
func writeKit(dst io.Writer, plan Plan) error {
	archive := zip.NewWriter(dst)
	manifest, err := archive.Create("plan.json")
	if err != nil {
		return err
	}
	if err := json.NewEncoder(manifest).Encode(plan); err != nil {
		return err
	}
	names := []string{"README.md", "check_data.py", "pytorch.py"}
	if plan.Template != "python" {
		names = append(names, plan.Template+".py")
	}
	for _, name := range names {
		body, err := examples.ReadFile("examples/" + name)
		if err != nil {
			return err
		}
		entry, err := archive.Create(name)
		if err != nil {
			return err
		}
		if _, err := entry.Write(body); err != nil {
			return err
		}
	}
	return archive.Close()
}
