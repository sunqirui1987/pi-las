// 本文件在七牛保存不可变的示范与标注清单。原始媒体沿用登记的来源和修订。
package dataset

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// ResultIndex 是结算事务唯一接收的结果元数据，不包含动作或标注正文。
type ResultIndex struct {
	File    entity.CloudFile
	Sources map[string]storage.Location
}

// PreparedResult 只在写入并核验清单后生成，不能由控制台指定对象或授权范围。
type PreparedResult struct {
	workspace string
	location  storage.Location
	count     int
	index     ResultIndex
}

// resultManifest 只公开示范数据，来源的物理位置与凭证不写入文件。
type resultManifest struct {
	Samples []PreviewSample `json:"samples"`
}

// SameTimeline 按生效时间比对主轨，独立解码的指针地址不参与比较。
func SameTimeline(a, b []lerobot.ActionSegment) bool {
	return slices.EqualFunc(a, b, func(left, right lerobot.ActionSegment) bool {
		if left.InstructionStart() != right.InstructionStart() {
			return false
		}
		left.SubtaskStart, right.SubtaskStart = nil, nil
		return left == right
	})
}

// validateTimelines 核对工作流或人工选定的主轨与预览、导出和训练共用的分段。
// 原始录制可以只有动作区间。指定主轨后禁止猜测分支，空数组也必须覆盖原动作。
func (manifest resultManifest) validateTimelines() error {
	for _, sample := range manifest.Samples {
		if sample.PrimaryAction == "" {
			continue
		}
		matched := false
		for _, annotation := range sample.Annotations {
			if annotation.ID != sample.PrimaryAction {
				continue
			}
			projected := sample
			if matched || projected.ApplyActionSummary(annotation.Text) != nil ||
				!SameTimeline(projected.Episode.ActionSegments, sample.Episode.ActionSegments) {
				return domain.Problem("OPERATOR_OUTPUT_INVALID", "primary_action", "动作主轨与示范时间轴不一致，请核对结果标注")
			}
			matched = true
		}
		if !matched {
			return domain.Problem("OPERATOR_OUTPUT_INVALID", "primary_action", "示范缺少指定的动作主轨")
		}
	}
	return nil
}

// ResultTarget 在全流程预检和人工另存时确定唯一授权根，不借用录制读权限。
func (s *DatasetService) ResultTarget(ctx context.Context) (storage.Location, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return storage.Location{}, err
	}
	root, err := cloudfile.Target(ctx, s.writer, actor.WorkspaceID)
	if err != nil {
		return storage.Location{}, err
	}
	if err := s.writer.CheckResultRoot(ctx, actor.WorkspaceID, root); err != nil {
		return storage.Location{}, err
	}
	return root, nil
}

// manifestKey 用工作台和内容摘要隔离不可变清单。重试同一份结果时只核验原对象。
func manifestKey(workspace, digest string) string {
	return storage.WorkflowPrefix + cloudfile.Digest([]byte(workspace)) + "/" + digest + "/manifest.json"
}

// PrepareResult 在事务外写入云端，写入或回读失败不生成数据库引用。
func (s *DatasetService) PrepareResult(ctx context.Context, root storage.Location, snapshot ResultSnapshot) (PreparedResult, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return PreparedResult{}, err
	}
	if !root.Valid() || root.Artifact != "" || len(snapshot.Samples) == 0 {
		return PreparedResult{}, domain.Problem("NO_ALLOWED_ROUTE", "connection_id", "缺少有效的结果目录或示范，请重新预检")
	}
	manifest := resultManifest{Samples: snapshot.Samples}
	if err := manifest.validateTimelines(); err != nil {
		return PreparedResult{}, err
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return PreparedResult{}, err
	}
	if len(data) > 256<<20 {
		return PreparedResult{}, domain.Problem("DATASET_LIMIT", "dataset_id", "结果清单超过 256 MiB，请分批处理")
	}
	digest := cloudfile.Digest(data)
	key := manifestKey(actor.WorkspaceID, digest)
	// 每次保存只提交包含全部标注和原始修订的清单。视频与轨迹保持原引用，独立文件由显式导出生成。
	file, err := cloudfile.Write(ctx, s.writer, actor.WorkspaceID, root, key, data)
	if err != nil {
		return PreparedResult{}, err
	}
	return PreparedResult{
		workspace: actor.WorkspaceID,
		location:  snapshot.Location,
		count:     len(snapshot.Samples),
		index:     ResultIndex{File: file, Sources: snapshot.Sources},
	}, nil
}

// resultRoot 只从服务端已核验的元数据还原授权根。
func resultRoot(file entity.CloudFile) storage.Location {
	return storage.Location{ConnectionID: file.ConnectionID, Bucket: file.Bucket, Prefix: file.Prefix}
}

// checkPreparedResult 在登记事务中重新检查当前成员、工作台及原结果根，不发起网络请求。
func (s *DatasetService) checkPreparedResult(ctx context.Context, prepared PreparedResult) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if prepared.workspace != actor.WorkspaceID || prepared.count < 1 {
		return storage.NoReadRoute()
	}
	return s.writer.CheckResultRoot(ctx, actor.WorkspaceID, resultRoot(prepared.index.File))
}

// datasetWithSamples 只在需要正文的路径读取清单。结果根被停用、对象变化时均停止。
func (s *DatasetService) datasetWithSamples(ctx context.Context, workspace, id string) (Dataset, error) {
	return s.samplesForLabels(ctx, workspace, id, "")
}

// samplesForLabels 在读云对象前选定清单，历史版本独立于当前清单的正文。
func (s *DatasetService) samplesForLabels(ctx context.Context, workspace, id, labels string) (Dataset, error) {
	item, err := s.repository.Dataset(ctx, workspace, id)
	if err != nil || !item.IsResult {
		return item, err
	}

	if labels != "" {
		previous, found, err := s.repository.LabelRevision(ctx, workspace, id, labels)
		if err != nil {
			return Dataset{}, err
		}
		if found {
			item.Manifest = previous
		}
	}
	file := item.Manifest
	// 登记的不可变对象键随历史修订保留，不能根据当前目录规则重建或试探其他键。
	suffix := "/" + cloudfile.Digest([]byte(workspace)) + "/" + file.Digest + "/manifest.json"
	if !strings.HasSuffix(file.ObjectKey, suffix) || item.Result == nil {
		return Dataset{}, storage.NoReadRoute()
	}
	data, err := cloudfile.Read(ctx, s.writer, workspace, file)
	if err != nil {
		return Dataset{}, err
	}
	var manifest resultManifest
	if json.Unmarshal(data, &manifest) != nil || item.Episodes == nil || len(manifest.Samples) != *item.Episodes || len(manifest.Samples) == 0 {
		return Dataset{}, previewRevisionChanged()
	}
	if err := manifest.validateTimelines(); err != nil {
		return Dataset{}, err
	}
	item.Result.ResultRevision = file.Digest
	item.Result.Samples = manifest.Samples
	return item, nil
}
