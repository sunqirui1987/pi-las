// 本文件只从 LAS 已确认的深度任务取回伪彩 MP4。临时下载地址不会进入共享清单、日志或浏览器。
package dataset

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// DepthSelection 仅由已经核验的当前结果清单生成。
type DepthSelection struct{ Run, Node, Field, Sample, Revision string }

// DepthTask 为工作流私有回执，不能作为控制台响应。
type DepthTask struct {
	ID     string `json:"-"`
	Output []byte `json:"-"`
}

func depthUnavailable() error {
	return domain.Problem("NOT_FOUND", "annotation", "当前标注没有可读取的深度视频，原产物可能已过期")
}

// depthVideo 只从固定地域的 LAS 输出读取，不接收标注正文、文件名或用户提供的地址。
func depthVideo(ctx context.Context, client *http.Client, output []byte) ([]byte, error) {
	var report struct {
		Artifacts []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"artifacts"`
	}
	if json.Unmarshal(output, &report) != nil {
		return nil, depthUnavailable()
	}
	var address string
	for _, a := range report.Artifacts {
		if !strings.HasSuffix(strings.ToLower(path.Base(a.Name)), "depth_visualization.mp4") {
			continue
		}
		host, err := modelconnection.MediaHost(a.URL, false)
		if address != "" || err != nil || host != "las-ai-cn-beijing-online.tos-cn-beijing.volces.com" {
			return nil, depthUnavailable()
		}
		address = a.URL
	}
	if address == "" {
		return nil, depthUnavailable()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, depthUnavailable()
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, depthUnavailable()
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxVideoBytes {
		return nil, depthUnavailable()
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxVideoBytes+1))
	if err != nil || len(body) > maxVideoBytes || (resp.ContentLength >= 0 && int64(len(body)) != resp.ContentLength) || len(body) < 16 || !bytes.Equal(body[4:8], []byte("ftyp")) {
		return nil, depthUnavailable()
	}
	return body, nil
}

// ArchiveDepth 在步骤结算前或老版本首次预览时归档。云端读写不持有数据库事务。
func (s *DatasetService) ArchiveDepth(ctx context.Context, root storage.Location, task DepthTask) ([]byte, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	workspace := actor.WorkspaceID
	if err := s.acquireVideoSlot(ctx, true); err != nil {
		return nil, err
	}
	defer func() { <-s.videoSlots }()
	file, found, err := s.repository.DepthPreview(ctx, workspace, task.ID)
	if err != nil {
		return nil, err
	}
	prefix := storage.WorkflowPrefix + cloudfile.Digest([]byte(workspace)) + "/depth/"
	if found {
		if file.Size > maxVideoBytes || file.ObjectKey != prefix+file.Digest+".mp4" {
			return nil, storage.NoReadRoute()
		}
		return cloudfile.Read(ctx, s.writer, workspace, file)
	}
	if err := s.writer.CheckResultRoot(ctx, workspace, root); err != nil {
		return nil, err
	}
	body, err := depthVideo(ctx, modelconnection.NewHTTPClient(), task.Output)
	if err != nil {
		return nil, err
	}
	file, err = cloudfile.Write(ctx, s.writer, workspace, root, prefix+cloudfile.Digest(body)+".mp4", body)
	if err != nil {
		return nil, err
	}
	if err := s.repository.SaveDepthPreview(ctx, entity.DepthPreview{WorkspaceID: workspace, TaskID: task.ID, File: file}); err != nil {
		return nil, err
	}
	return body, nil
}

// PreviewDepth 只允许当前工作台可读结果中关联的真实深度任务，移除标注或换版即失效。
func (s *DatasetService) PreviewDepth(ctx context.Context, id string, episode int, revision, annotation string) ([]byte, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	item, err := s.datasetWithSamples(read, actor.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	if item.Result == nil || episode < 0 || episode >= len(item.Result.Samples) {
		return nil, depthUnavailable()
	}
	sample := item.Result.Samples[episode]
	if sample.Episode.Index != int64(episode) || sample.Revision != revision {
		return nil, previewRevisionChanged()
	}
	var key DepthSelection
	for _, a := range sample.Annotations {
		if a.ID != annotation || a.OperatorID != "las_video_depth" {
			continue
		}
		parts := strings.Split(a.ID, "/")
		if len(parts) != 3 || parts[2] != a.Field {
			return nil, depthUnavailable()
		}
		key = DepthSelection{Run: parts[0], Node: parts[1], Field: parts[2], Sample: sample.ID, Revision: sample.Revision}
		break
	}
	if key.Run == "" {
		return nil, depthUnavailable()
	}
	if err := s.authorizeResult(read, actor.WorkspaceID, *item.Result); err != nil {
		return nil, err
	}
	task, err := s.repository.DepthTask(read, actor.WorkspaceID, key)
	if err != nil {
		return nil, err
	}
	body, err := s.ArchiveDepth(read, resultRoot(item.Manifest), task)
	if err != nil {
		return nil, err
	}
	current, err := s.repository.Dataset(read, actor.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	if current.Manifest != item.Manifest {
		return nil, previewRevisionChanged()
	}
	return body, nil
}
