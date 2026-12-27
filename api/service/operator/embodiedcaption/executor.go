// Package embodiedcaption 将完整数据集按 Episode 投递给 OpenAI 兼容的 Seed 接口。
package embodiedcaption

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// Connections 提供运行固定且仍然有效的连接；实现不对浏览器公开凭证。
type Connections interface {
	// Connection 读取精确连接修订，轮换后拒绝该运行派发。
	Connection(context.Context, string, string) (modelconnection.Connection, error)
}

// Executor 不发布共享结果；只有整批标注成功才返回完整数据包。
type Executor struct {
	connections Connections
	client      *http.Client
}

// NewExecutor 注入凭证仓储和已限制外发路径的客户端。
func NewExecutor(connections Connections, client *http.Client) *Executor {
	return &Executor{connections: connections, client: client}
}

// captionParameters 解码图中已按代码版本校验的相机、任务规则和模型采样率。
type captionParameters struct {
	CameraKey string  `json:"camera_key"`
	Query     string  `json:"query"`
	FPS       float64 `json:"fps"`
}

// episodeCaption 把片段相对时间关联回固定 Episode 和选定相机。
type episodeCaption struct {
	Index    int64   `json:"episode_index"`
	Revision string  `json:"input_revision"`
	Camera   string  `json:"camera_key"`
	Duration float64 `json:"duration_seconds"`
	annotation
}

// captionManifest 是追加到输出数据集的 v1 文件。
type captionManifest struct {
	OperatorID      string           `json:"operator_id"`
	OperatorVersion string           `json:"operator_version"`
	Model           string           `json:"model"`
	InputSnapshot   string           `json:"input_snapshot_id"`
	Episodes        []episodeCaption `json:"episodes"`
}

// ExecuteOperator 先预检全部机位，再逐 Episode 解码；外发前复核源、目标、操作人和连接。
func (e *Executor) ExecuteOperator(ctx context.Context, call operator.Call) (dataset.Bundle, error) {
	if call.OperatorID != ID || call.Version != Version || call.BeforeDispatch == nil {
		return dataset.Bundle{}, domain.Problem("INTERNAL_ERROR", "operator_id", "固定标注算子计划无效")
	}
	if len(call.Snapshot.Members) == 0 {
		return dataset.Bundle{}, domain.Problem("NO_READABLE_SAMPLE", "dataset_id", "具身语义标注需要至少一条带视频的 Episode")
	}
	reader, err := dataset.NewBundleEvidenceReader(ctx, call.Snapshot, call.Input)
	if err != nil {
		return dataset.Bundle{}, err
	}
	var parameters captionParameters
	if err := json.Unmarshal(call.Config.Parameters, &parameters); err != nil {
		return dataset.Bundle{}, domain.Problem("INTERNAL_ERROR", "parameters", "固定标注参数无效")
	}
	fps := parameters.FPS
	if fps == 0 {
		fps = 4
	}
	cameras := make([]dataset.CameraSegment, len(call.Snapshot.Members))
	for index, sample := range call.Snapshot.Members {
		cameras[index], err = reader.CaptionCamera(sample.ID, parameters.CameraKey)
		if err != nil {
			return dataset.Bundle{}, err
		}
	}
	manifest := captionManifest{
		OperatorID: call.OperatorID, OperatorVersion: call.Version, Model: ModelID,
		InputSnapshot: call.Snapshot.ID, Episodes: make([]episodeCaption, 0, len(cameras)),
	}
	for index, sample := range call.Snapshot.Members {
		episode := sample.Episode.Index
		if err := call.Report(ctx, operator.Diagnostic{Code: operator.DiagnosticClipPreparing, Episode: episode}); err != nil {
			return dataset.Bundle{}, err
		}
		camera := cameras[index]
		clip, err := reader.CaptionClip(ctx, sample.ID, camera)
		if err != nil {
			return dataset.Bundle{}, err
		}
		connection, err := e.connections.Connection(ctx, call.Workspace, call.Config.ConnectionRevision)
		if err != nil {
			return dataset.Bundle{}, err
		}
		duration := camera.To - camera.From
		result, err := e.caption(ctx, connection, clip, fps, duration, parameters.Query, call, episode)
		if err != nil {
			return dataset.Bundle{}, err
		}
		if err := call.Report(ctx, operator.Diagnostic{Code: operator.DiagnosticAnnotationValidated, Episode: episode}); err != nil {
			return dataset.Bundle{}, err
		}
		manifest.Episodes = append(manifest.Episodes, episodeCaption{
			Index: sample.Episode.Index, Revision: sample.Revision, Camera: camera.Key, Duration: duration, annotation: result,
		})
	}
	if _, err := e.connections.Connection(ctx, call.Workspace, call.Config.ConnectionRevision); err != nil {
		return dataset.Bundle{}, err
	}
	body, err := json.Marshal(manifest)
	if err != nil {
		return dataset.Bundle{}, err
	}
	return call.Input.AppendReport("pilas/annotations/embodied-caption", body)
}
