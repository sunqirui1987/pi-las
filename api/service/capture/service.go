// Package capture 按成员授权接收通道并封存 LeRobot 数据集，不向设备发送控制命令。
package capture

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
)

// Repository 与幂等仓储共享事务，设备写入在锁定录制后进行。
type Repository interface {
	// BindCapture 只更新本人有效上传的 Key 关联。
	BindCapture(context.Context, auth.Identity, string, string) error
	// DeviceIdentity 只把匹配的客户身份限定到一条有效录制。
	DeviceIdentity(context.Context, auth.Identity, string) (auth.Identity, error)
	// SaveFiles 与封存状态原子提交生成文件索引。
	SaveFiles(context.Context, []entity.CaptureFile) error
	// Files 只读取已授权录制的文件索引。
	Files(context.Context, entity.Capture) ([]entity.CaptureFile, error)
	// Control 按发起人和当前状态提交订阅启停意图。
	Control(context.Context, auth.Identity, string, string, string) error
	// CreateCapture 限额内创建单次授权。
	CreateCapture(context.Context, *entity.Capture) error
	// Registered 查询本人记录对应的共享登记。
	Registered(context.Context, auth.Identity) (map[string]string, error)
	// Captures 列出本人创建的记录。
	Captures(context.Context, auth.Identity) ([]entity.Capture, error)
	// DeleteCapture 撤销并清理本人未登记的记录。
	DeleteCapture(context.Context, auth.Identity, string) error
	// Recording 按操作人或设备范围查询，写事务内锁定录制。
	Recording(context.Context, auth.Identity, string) (entity.Capture, error)
	// SaveCapture 保存状态、清单与接收进度。
	SaveCapture(context.Context, entity.Capture, string) error
	// Parts 返回有序的分片索引。
	Parts(context.Context, entity.Capture) ([]entity.CapturePart, error)
	// AddPart 持久化已校验的分片。
	AddPart(context.Context, *entity.CapturePart) error
	// SharedRecording 查询仍由共享数据集引用的封存原件。
	SharedRecording(context.Context, string, string) (entity.Capture, error)
}

// Service 维护录制仓储与网关的 DDS 域。
type Service struct {
	keys     auth.KeyResolver
	builders chan struct{}
	repo     Repository
	cloud    cloudfile.Store
	domainID int
}

// NewService 注入网关已有的工作台事务仓储。
func NewService(repo Repository, cloud cloudfile.Store, keys auth.KeyResolver, domainID int) *Service {
	return &Service{
		keys:     keys,
		builders: make(chan struct{}, 2),
		repo:     repo,
		cloud:    cloud,
		domainID: domainID,
	}
}

// Summary 为成员提供可刷新进度，不含凭证、原始样本和授权摘要。
type Summary struct {
	Task          string     `json:"task,omitempty"`
	APIKeyID      *string    `json:"api_key_id,omitempty"`
	Format        string     `json:"format,omitempty"`
	Topics        []Topic    `json:"topics,omitempty"`
	Device        string     `json:"device,omitempty"`
	RecordedAt    *time.Time `json:"recorded_at,omitempty"`
	DurationNS    *int64     `json:"duration_ns,omitempty"`
	Managed       bool       `json:"managed"`
	Failure       string     `json:"failure,omitempty"`
	FailureDetail string     `json:"failure_detail,omitempty"`
	DatasetID     string     `json:"dataset_id,omitempty"`
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	State         string     `json:"state"`
	Parts         int        `json:"parts"`
	Bytes         int64      `json:"bytes"`
	ExpiresAt     time.Time  `json:"expires_at"`
}

// summary 仅将未完成且凭证失效的录制标记为过期。
func summary(row entity.Capture) Summary {
	var request plan
	state := row.State
	if len(row.Plan) > 0 && json.Unmarshal(row.Plan, &request) != nil {
		state = "FAILED"
	}
	var topics []Topic
	for _, stream := range request.Streams {
		topics = append(topics, Topic{
			Key:         stream.Key,
			Action:      stream.Kind == "action",
			Topic:       stream.Topic,
			MessageType: stream.MessageType,
			Hz:          stream.Hz,
		})
	}
	if time.Now().After(row.ExpiresAt) && state != "SEALED" && state != "ABORTED" && state != "FAILED" {
		state = "EXPIRED"
	}
	// 故障码用于分类，只有已审核的样本与容量提示带有安全详情。
	failure, detail, _ := strings.Cut(row.Failure, "|")
	if failure != "INVALID_SAMPLE" && failure != "DATASET_LIMIT" {
		detail = ""
	}
	return Summary{
		FailureDetail: detail,
		APIKeyID:      row.APIKeyID,
		Format:        outputFormat(row),
		Topics:        topics,
		Task:          request.Task,
		ID:            row.ID,
		Name:          row.Name,
		Device:        row.Device,
		RecordedAt:    row.StartedAt,
		DurationNS:    row.DurationNS,
		Managed:       len(row.Plan) > 0,
		Failure:       failure,
		State:         state,
		Parts:         row.Parts,
		Bytes:         row.Bytes,
		ExpiresAt:     row.ExpiresAt,
	}
}

// validText 拒绝空白、控制字符与超长文本。
func validText(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsFunc(value, unicode.IsControl) && utf8.RuneCountInString(value) <= limit
}

// RecordingIdentity 在读取正文和重放回执前，核对当前 Key 的录制关联。
func (s *Service) RecordingIdentity(ctx context.Context, id string) (auth.Identity, error) {
	actor, err := auth.RequireAPIKey(ctx)
	if err != nil {
		return auth.Identity{}, err
	}
	return s.repo.DeviceIdentity(ctx, actor, id)
}

// Create 绑定有效工作台 Key，只保存公开编号。
func (s *Service) Create(ctx context.Context, name, keyID string) (Summary, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Summary{}, err
	}
	if !validText(name, 80) {
		return Summary{}, invalid("name", "请输入不超过 80 字的采集名称")
	}
	if err := auth.CheckKey(ctx, s.keys, actor, keyID); err != nil {
		return Summary{}, err
	}
	row := entity.Capture{
		WorkspaceID: actor.WorkspaceID,
		ID:          domain.ID("rec_"),
		Owner:       actor.Subject,
		Name:        strings.TrimSpace(name),
		APIKeyID:    &keyID,
		State:       "WAITING",
		ExpiresAt:   time.Now().Add(24 * time.Hour),
	}
	if err := s.repo.CreateCapture(ctx, &row); err != nil {
		return Summary{}, err
	}
	return summary(row), nil
}

// Bind 允许录制发起人更换已撤销的 Key 或为已有录制补充关联。
func (s *Service) Bind(ctx context.Context, id, keyID string) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if err := auth.CheckKey(ctx, s.keys, actor, keyID); err != nil {
		return err
	}
	return s.repo.BindCapture(ctx, actor, id, keyID)
}

// List 返回当前成员的采集列表。
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.Captures(ctx, actor)
	if err != nil {
		return nil, err
	}
	registered, err := s.repo.Registered(ctx, actor)
	if err != nil {
		return nil, err
	}
	result := make([]Summary, 0, len(rows))
	for _, row := range rows {
		item := summary(row)
		item.DatasetID = registered[row.ID]
		result = append(result, item)
	}
	return result, nil
}

// Delete 删除个人记录，已有共享引用时由外键拒绝。
func (s *Service) Delete(ctx context.Context, id string) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	return s.repo.DeleteCapture(ctx, actor, id)
}

// Sealed 核验发起人及封存状态，提供登记所需的设备与录制信息。
func (s *Service) Sealed(ctx context.Context, id string) (Summary, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Summary{}, err
	}
	row, err := s.repo.Recording(ctx, actor, id)
	if err != nil {
		return Summary{}, err
	}
	if outputFormat(row) != entity.DatasetFormat {
		return Summary{}, conflict()
	}
	return summary(row), nil
}

// receiving 停止请求后仍允许设备排空缓存并提交最终清单。
func receiving(state string) bool {
	return state == "RECEIVING" || state == "STOPPING"
}

// Control 只允许对本人启动的接收器发送有限的订阅意图。
func (s *Service) Control(ctx context.Context, id, action string) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	switch action {
	case "stop":
		return s.repo.Control(ctx, actor, id, "RECEIVING", "STOPPING")
	default:
		return invalid("action", "只支持停止接收")
	}
}
