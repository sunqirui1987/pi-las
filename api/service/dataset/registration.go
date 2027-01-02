// 本文件管理共享数据集的登记信息、查询与删除。
package dataset

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Provenance 表示来自设备端或成员明确填写的录制信息，缺失时不推算。
type Provenance struct {
	Device     string     `json:"device,omitempty"`
	RecordedAt *time.Time `json:"recorded_at,omitempty"`
}

// validate 拒绝不可显示的设备标识与明显错误的现场时间。
func (p Provenance) validate() error {
	if p.Device != "" && (!validDatasetName(p.Device) || strings.TrimSpace(p.Device) == "") {
		return domain.Problem("INVALID_INPUT", "device", "请核对设备名称")
	}
	if p.RecordedAt != nil && (p.RecordedAt.Year() < 1970 || p.RecordedAt.After(time.Now().Add(5*time.Minute))) {
		return domain.Problem("INVALID_INPUT", "recorded_at", "录制时间超出有效范围")
	}
	return nil
}

// leRobotFormat 是封存和结果发布的唯一格式。
const leRobotFormat = "LEROBOT_V3"

// Dataset 暴露登记元数据，不包含 Kodo 授权原点或凭证。
type Dataset struct {
	// Provenance 保留原件的设备名称和采集时刻。
	Provenance
	CreatedAt       *time.Time       `json:"created_at,omitempty"`
	Conversion      *Conversion      `json:"conversion,omitempty"`
	PreviewKind     string           `json:"preview_kind,omitempty"`
	DurationNS      *int64           `json:"duration_ns,omitempty"`
	Format          string           `json:"format,omitempty"`
	RecordingID     *string          `json:"-"`
	IsResult        bool             `json:"is_result,omitempty"`
	ResultDirectory string           `json:"result_directory,omitempty"`
	Manifest        entity.CloudFile `json:"-"`
	Result          *ResultSnapshot  `json:"-"`
	Source          Source           `json:"source"`
	Episodes        *int             `json:"episodes,omitempty"`
	ID              string           `json:"dataset_id"`
	Name            string           `json:"name"`
	DisplayName     string           `json:"display_name,omitempty"`
	Location        storage.Location `json:"location,omitzero"`
}

// Source 区分登记当前是否指向录制目录。
type Source string

const (
	// SourceMultiple 表示已发布的结果来自多个独立录制位置。
	SourceMultiple Source = "MULTIPLE"
	// SourceCapture 引用设备封存的录制，按登记格式选择播放器。
	SourceCapture Source = "CAPTURE"
	// SourceKodo 表示登记后仍从原目录读取。
	SourceKodo Source = "KODO"
	// SourceUnbound 表示仅登记名称，尚未绑定录制目录。
	SourceUnbound Source = "UNBOUND"
)

// CatalogQuery 通过上页返回的游标继续读取共享登记。
type CatalogQuery struct {
	Search string
	After  string
	Kind   string
}

// CatalogScope 按创建时间和编号定位下一页。仅有编号时继续读取时间未知的历史登记。
type CatalogScope struct {
	Search     string
	Kind       string
	BeforeTime *time.Time
	BeforeID   string
}

// CatalogPage 仅返回当前页，下一页从最后一个可见登记之后开始。
type CatalogPage struct {
	Pending bool      `json:"pending,omitempty"`
	Items   []Dataset `json:"items"`
	Next    string    `json:"next,omitempty"`
}

// CatalogSize 限制每页关联查询、响应和前端渲染的规模。
const CatalogSize = 50

// List 按当前成员所属工作台读取有界列表。
func (s *DatasetService) List(ctx context.Context, query CatalogQuery) (CatalogPage, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return CatalogPage{}, err
	}
	switch query.Kind {
	case "", "all", "recording", "result", "unbound", "ready":
	default:
		return CatalogPage{}, domain.Problem("INVALID_INPUT", "kind", "不支持的数据集筛选条件")
	}
	if len(query.Search) > 1024 || len(query.After) > 1024 || strings.ContainsRune(query.After, 0) || strings.ContainsRune(query.Search, 0) {
		return CatalogPage{}, domain.Problem("INVALID_INPUT", "query", "搜索条件或游标无效")
	}
	scope := CatalogScope{Search: query.Search, Kind: query.Kind}
	if query.After != "" {
		stamp, id, ok := strings.Cut(query.After, "~")
		if !ok || id == "" {
			return CatalogPage{}, domain.Problem("INVALID_INPUT", "after", "数据集列表游标无效")
		}
		scope.BeforeID = id
		if stamp != "" {
			at, err := time.Parse(time.RFC3339Nano, stamp)
			if err != nil {
				return CatalogPage{}, domain.Problem("INVALID_INPUT", "after", "数据集列表游标无效")
			}
			scope.BeforeTime = &at
		}
	}
	var page CatalogPage
	if query.Kind == "ready" {
		// 先检查排队项，再查就绪页。若转换在中途完成，当前页或下一次刷新可见。
		page.Pending, err = s.repository.HasPendingConversions(ctx, identity.WorkspaceID, scope)
		if err != nil {
			return CatalogPage{}, err
		}
	}
	items, err := s.repository.Datasets(ctx, identity.WorkspaceID, scope)
	if err != nil {
		return CatalogPage{}, err
	}
	page.Items = items
	if len(items) > CatalogSize {
		page.Items = items[:CatalogSize]
		last := page.Items[CatalogSize-1]
		stamp := ""
		if last.CreatedAt != nil {
			stamp = last.CreatedAt.UTC().Format(time.RFC3339Nano)
		}
		page.Next = stamp + "~" + last.ID
	}
	for i := range page.Items {
		page.Items[i].describe()
	}
	return page, nil
}

// Detail 读取当前工作台的数据集登记元数据，不访问 Kodo。
func (s *DatasetService) Detail(ctx context.Context, id string) (Dataset, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return Dataset{}, err
	}
	item, err := s.repository.Dataset(ctx, identity.WorkspaceID, id)
	if err != nil {
		return Dataset{}, err
	}
	if item.IsResult {
		if err := s.writer.CheckResultRoot(ctx, identity.WorkspaceID, resultRoot(item.Manifest)); err != nil {
			return Dataset{}, err
		}
		item.ResultDirectory = item.Manifest.Bucket + "/" + item.Manifest.Prefix + strings.TrimSuffix(item.Manifest.ObjectKey, "manifest.json")
	}
	item.describe()
	return item, nil
}

// Metadata 指定登记名称和可选显示名称，空显示名称恢复按登记名称展示。
type Metadata struct {
	Origin      *Provenance `json:"origin,omitempty"`
	Name        string      `json:"name"`
	DisplayName string      `json:"display_name"`
}

// Normalized 对两个名称去除首尾空白，确保等效提交共用幂等摘要。
func (input Metadata) Normalized() Metadata {
	input.Name = strings.TrimSpace(input.Name)
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	return input
}

// UpdateMetadata 仅允许共享工作台成员编辑指定登记的名称。
func (s *DatasetService) UpdateMetadata(ctx context.Context, id string, input Metadata) error {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if err := validateMetadata(input); err != nil {
		return err
	}
	return s.repository.UpdateDatasetMetadata(ctx, identity.WorkspaceID, id, input)
}

// validateMetadata 对重命名与目录编辑应用相同的名称约束。
func validateMetadata(input Metadata) error {
	if input.Origin != nil {
		if err := input.Origin.validate(); err != nil {
			return err
		}
	}
	if !validDatasetName(input.Name) {
		return domain.Problem("INVALID_INPUT", "name", "请输入不超过 120 个字符的数据集名称")
	}
	if input.DisplayName != "" && !validDatasetName(input.DisplayName) {
		return domain.Problem("INVALID_INPUT", "display_name", "请输入不超过 120 个字符的显示名称")
	}
	return nil
}

// Delete 移除指定登记及其结果索引，存储对象保留在原目录。
func (s *DatasetService) Delete(ctx context.Context, id string) error {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	return s.repository.DeleteDataset(ctx, identity.WorkspaceID, id)
}

// describe 向控制台展示实际来源。内部托管标识留在固定快照，不作为云端目录对外返回。
func (item *Dataset) describe() {
	item.PreviewKind = item.previewKind()
	item.Location.Artifact = ""
	if !item.IsResult {
		return
	}
	if _, ok := item.Location.CaptureDataset(); ok {
		item.Source = SourceCapture
		item.Location = storage.Location{}
	} else if !item.Location.Valid() {
		item.Source = SourceMultiple
	}
}

// previewKind 按内容与来源选择读取器，工作流选择不要求一定带视频。
func (item Dataset) previewKind() string {
	if item.Conversion != nil && item.Conversion.State != Ready {
		return "containers"
	}
	if item.Format == leRobotFormat && item.Source != SourceUnbound {
		return "episodes"
	}
	if item.Source == SourceKodo {
		return "containers"
	}
	return ""
}

// requireEpisodes 检查来源是否允许读取或转换，实际的通道和机位由索引决定。
func (item Dataset) requireEpisodes() error {
	if item.Conversion != nil && item.Conversion.State != Ready {
		return domain.Problem("INVALID_INPUT", "format", "请先在数据集页面完成录制转换")
	}
	if item.IsResult && item.Result != nil && len(item.Result.Sources) > 0 {
		return nil
	}
	if item.Source == SourceCapture && item.Format == leRobotFormat {
		return nil
	}
	if item.Source == SourceCapture {
		return domain.Problem("INVALID_INPUT", "format", "设备录制须先封存为 LeRobot")
	}
	if item.Source != SourceKodo || !item.Location.Valid() {
		return domain.Problem("NO_ALLOWED_ROUTE", "location", "数据集尚未绑定可读的录制目录")
	}
	return nil
}

// validDatasetName 约束登记名称长度及字符。
func validDatasetName(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 120 && !strings.ContainsFunc(name, unicode.IsControl)
}
