// Package httpdataset 执行固定的 HTTPS 数据集调用协议，不接受服务返回的访问地址。
package httpdataset

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// maxEnvelope 包含 32 MiB 二进制数据的 Base64 膨胀和目录描述。
const maxEnvelope = 48 << 20

// Client 为普通 API 算子提供受限的同步调用。
type Client struct {
	http *http.Client
}

// New 使用与登记探测相同的公网地址校验且禁止代理和跳转。
func New() *Client {
	return &Client{http: operator.NewPublicOperatorClient()}
}

// Invocation 固定调用标识、算子版本和唯一输入数据集。
type Invocation struct {
	RequestID       string       `json:"request_id"`
	OperatorID      string       `json:"operator_id"`
	OperatorVersion string       `json:"operator_version"`
	Input           InputDataset `json:"input"`
}

// InputDataset 只发送公开引用和相对文件，不序列化内部快照或存储授权。
type InputDataset struct {
	dataset.DatasetReference
	Files []File `json:"files"`
}

// File 是经过 LeRobot V3 目录校验的相对文件，正文在 JSON 中编码为 Base64。
type File struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
}

// Response 只接受内联结果数据集，网关自行分配结果引用。
type Response struct {
	RequestID string        `json:"request_id"`
	Output    OutputDataset `json:"output"`
}

// OutputDataset 描述一个尚未通过网关验证的结果目录。
type OutputDataset struct {
	Files []File `json:"files"`
}

// NewInputDataset 从快照和正文构造外发白名单字段。
func NewInputDataset(snapshot dataset.Snapshot, bundle dataset.Bundle) InputDataset {
	files := make([]File, 0, len(bundle.Files))
	for _, file := range bundle.Files {
		files = append(files, File{Path: file.Path, Content: file.Content})
	}
	return InputDataset{DatasetReference: dataset.DatasetReference{
		DatasetID: snapshot.DatasetID, SnapshotID: snapshot.ID, Format: dataset.LeRobotV3, EpisodeCount: len(snapshot.Members),
	}, Files: files}
}

// Execute 发送一次固定请求；不能确认服务响应时，禁止自动重放。
func (c *Client) Execute(ctx context.Context, baseURL string, invocation Invocation) (dataset.Bundle, error) {
	endpoint, err := operator.DatasetInvokeURL(baseURL)
	if err != nil {
		return dataset.Bundle{}, err
	}
	body, err := json.Marshal(invocation)
	if err != nil || len(body) > maxEnvelope {
		return dataset.Bundle{}, domain.Problem("DATASET_LIMIT", "dataset_id", "数据集超过算子请求大小限制")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return dataset.Bundle{}, domain.Problem("NO_ALLOWED_ROUTE", "operator_id", "普通 API 算子地址不可用")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	// 禁止请求体重放；算子执行的外部副作用不能由 HTTP 客户端自行重试。
	request.GetBody = nil
	response, err := c.http.Do(request)
	if err != nil {
		return dataset.Bundle{}, domain.Problem("OPERATOR_RESULT_UNKNOWN", "", "无法确认算子结果，未重新发送")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return dataset.Bundle{}, domain.Problem("OPERATOR_FAILED", "", "算子未返回 HTTP 200")
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return dataset.Bundle{}, invalidResponse()
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxEnvelope+1))
	if err != nil || len(data) > maxEnvelope {
		return dataset.Bundle{}, invalidResponse()
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var output Response
	if err := decoder.Decode(&output); err != nil || output.RequestID != invocation.RequestID || len(output.Output.Files) == 0 {
		return dataset.Bundle{}, invalidResponse()
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return dataset.Bundle{}, invalidResponse()
	}
	files := make([]dataset.BundleFile, 0, len(output.Output.Files))
	for _, file := range output.Output.Files {
		files = append(files, dataset.BundleFile{Path: file.Path, Content: file.Content})
	}
	return dataset.Bundle{Files: files}, nil
}

// invalidResponse 不向调用者暴露服务原文或存储位置。
func invalidResponse() error {
	return domain.Problem("INVALID_OPERATOR_RESPONSE", "", "算子未返回匹配本次请求的数据集文件")
}
