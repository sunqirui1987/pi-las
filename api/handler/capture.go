// 本文件分别处理成员授权与设备报文，下载原件时逐片写出。
package handler

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/capture"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// CaptureHandler 装配原件接收、成员登记与幂等回执。
type CaptureHandler struct {
	service  *capture.Service
	datasets *dataset.DatasetService
	receipts Receipts
}

// NewCaptureHandler 使用与数据集登记相同的事务边界。
func NewCaptureHandler(service *capture.Service, datasets *dataset.DatasetService, receipts Receipts) *CaptureHandler {
	return &CaptureHandler{service: service, datasets: datasets, receipts: receipts}
}

// Create 接收成员选择的工作台 API Key 编号。
func (h *CaptureHandler) Create(w http.ResponseWriter, r *http.Request) {
	var form struct {
		Name  string `json:"name"`
		KeyID string `json:"api_key_id"`
	}
	if err := ReadForm(w, r, &form); err != nil {
		Error(w, err)
		return
	}
	name := strings.TrimSpace(form.Name)
	writeOnce(w, r, h.receipts, "capture.create", "", http.StatusCreated, []string{name, form.KeyID}, func(ctx context.Context) (capture.Summary, error) {
		return h.service.Create(ctx, name, form.KeyID)
	})
}

// Bind 在回执事务内换绑正在接收的录制，记录编号而不记录凭证。
func (h *CaptureHandler) Bind(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var request struct {
		KeyID string `json:"api_key_id"`
	}
	if err := ReadFormLimit(w, r, &request, 256); err != nil {
		Error(w, err)
		return
	}
	commit := func(ctx context.Context) (bool, error) {
		return true, h.service.Bind(ctx, id, request.KeyID)
	}
	if writeOncePrepared(w, r, h.receipts, "capture.key", id, 200, request, nil, commit) != nil {
		logging.FromContext(r.Context()).InfoContext(r.Context(), "capture.key_receipt", "recording_id", id)
	}
}

// List 只列出当前登录成员的私人接收记录。
func (h *CaptureHandler) List(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.List(r.Context())
	respondResult(w, http.StatusOK, items, err)
}

// Delete 原子撤销上传权限并移除未登记的原件。
func (h *CaptureHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	writeOnce(w, r, h.receipts, "capture.delete", id, http.StatusOK, id, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, h.service.Delete(ctx, id)
	})
}

// Register 在同一事务内确认原件归属、封存状态与共享登记。
func (h *CaptureHandler) Register(w http.ResponseWriter, r *http.Request) {
	var form struct {
		Name string `json:"name"`
	}
	if err := ReadForm(w, r, &form); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("id")
	writeOnce(w, r, h.receipts, "capture.register", id, http.StatusCreated, form, func(ctx context.Context) (datasetRegistered, error) {
		recording, err := h.service.Sealed(ctx, id)
		if err != nil {
			return datasetRegistered{}, err
		}
		datasetID, err := h.datasets.RegisterCapture(ctx, id, strings.TrimSpace(form.Name), dataset.Provenance{
			Device:     recording.Device,
			RecordedAt: recording.RecordedAt,
		}, recording.DurationNS)
		return datasetRegistered{ID: datasetID}, err
	})
}

// Download 按路由区分本人原件和通过共享数据集读取的原件，禁止客户端选择权限模式。
func (h *CaptureHandler) Download(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("dataset_id")
	shared := id != ""
	if !shared {
		id = r.PathValue("id")
	}
	started := false
	err := h.service.Download(r.Context(), id, shared, func() io.Writer {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", "attachment; filename=lerobot.zip")
		started = true
		return w
	})
	if err != nil {
		if started {
			logging.FromContext(r.Context()).LogAttrs(r.Context(), slog.LevelError, "capture.download_interrupted", logging.ErrorAttrs(err)...)
			panic(http.ErrAbortHandler)
		}
		Error(w, err)
	}
}

// Receive 先按操作选择严格结构，再给唯一只读操作或原子回执路径。
func (h *CaptureHandler) Receive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, err := auth.RequireAPIKey(ctx)
	if err != nil {
		Error(w, err)
		return
	}
	recording, err := h.service.RecordingIdentity(ctx, r.PathValue("recording_id"))
	if err != nil {
		Error(w, err)
		return
	}
	// 回执按 API Key 和录制编号隔离，后续读写只持有该录制的权限。
	ctx = auth.WithIdentity(ctx, recording)
	r = r.WithContext(ctx)
	body, err := readJSONLimit(w, r, 16<<20)
	if err != nil {
		Error(w, err)
		return
	}
	var head capture.Header
	if !utf8.Valid(body) || json.Unmarshal(body, &head) != nil {
		Error(w, domain.Problem("INVALID_INPUT", "body", "设备正文无效"))
		return
	}
	var event any
	status := http.StatusOK
	switch head.Op {
	case "status":
		if err := decode(body, &head); err != nil {
			Error(w, err)
			return
		}
		reply, err := h.service.Status(ctx, head)
		respondResult(w, status, reply, err)
		return
	case "begin":
		event = &capture.Begin{}
		status = http.StatusCreated
	case "part":
		event = &capture.Part{}
	case "finish":
		event = &capture.Finish{}
	case "abort":
		event = &capture.Abort{}
	default:
		Error(w, domain.Problem("INVALID_INPUT", "op", "不支持的设备操作"))
		return
	}
	if err := decode(body, event); err != nil {
		Error(w, err)
		return
	}
	var prepared capture.Prepared
	var prepare func(context.Context) error
	if part, ok := event.(*capture.Part); ok {
		prepare = func(ctx context.Context) error {
			var err error
			prepared, err = h.service.PreparePart(ctx, *part)
			return err
		}
	}
	if finish, ok := event.(*capture.Finish); ok {
		prepare = func(ctx context.Context) error {
			var err error
			prepared, err = h.service.PrepareFinish(ctx, *finish)
			return err
		}
	}
	committed := writeForIdentity(w, r, h.receipts, actor, "capture."+head.Op, recording.Subject, status, event, prepare, func(ctx context.Context) (capture.Reply, error) {
		return h.service.Apply(ctx, head, event, prepared)
	})
	if committed != nil {
		logging.FromContext(ctx).InfoContext(ctx, "capture.receipt", "recording_id", recording.Subject, "operation", head.Op)
	}
}

// Control 接收成员操作，不接受命令、网络地址或动态话题。
func (h *CaptureHandler) Control(w http.ResponseWriter, r *http.Request) {
	var form struct {
		Action string `json:"action"`
	}
	if err := ReadForm(w, r, &form); err != nil {
		Error(w, err)
		return
	}
	id := r.PathValue("id")
	writeOnce(w, r, h.receipts, "capture.receiver", id, http.StatusOK, form, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, h.service.Control(ctx, id, form.Action)
	})
}

// LaunchROS 只受理结构化订阅参数，回执提交后由网关领取。
func (h *CaptureHandler) LaunchROS(w http.ResponseWriter, r *http.Request) {
	var form capture.Launch
	if err := ReadForm(w, r, &form); err != nil {
		Error(w, err)
		return
	}
	writeOnce(w, r, h.receipts, "capture.ros2", "", http.StatusAccepted, form, func(ctx context.Context) (capture.Summary, error) {
		return h.service.LaunchROS(ctx, form)
	})
}

// ReceiverOptions 供登录成员配置匹配现场的发布器。
func (h *CaptureHandler) ReceiverOptions(w http.ResponseWriter, r *http.Request) {
	respondResult(w, http.StatusOK, h.service.ReceiverOptions(), nil)
}
