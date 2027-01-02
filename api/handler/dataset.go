package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// datasetConsole 提供控制台所需的登记、换绑和预览操作；准备阶段不写登记。
type datasetConsole interface {
	// RetryConversion 重新排队仍然绑定且已失败的录制。
	RetryConversion(context.Context, string, string) error
	// UploadTestMedia 将受限的测试素材写入指定录制空间。
	UploadTestMedia(context.Context, string, storage.TestMedia) (string, error)
	// Quality 汇总已发布结果的标注覆盖情况。
	Quality(context.Context, string) (dataset.Quality, error)
	// PrepareReview 校验标注并准备不可变副本。
	PrepareReview(context.Context, string, dataset.Review) (dataset.PreparedReview, error)
	// CommitReview 在事务中保存校对结果。
	CommitReview(context.Context, dataset.PreparedReview) (string, error)
	// Targets 列出可写的结果连接。
	Targets(context.Context) ([]storage.Location, error)
	// Export 写入并回读独立结果目录。
	Export(context.Context, string, string) (dataset.ExportReceipt, error)
	// List 按名称筛选共享数据集登记，不读取存储对象。
	List(context.Context, dataset.CatalogQuery) (dataset.CatalogPage, error)
	// Detail 读取指定登记的元数据；目录当前是否可读取由预览另行检查。
	Detail(context.Context, string) (dataset.Dataset, error)
	// Locations 返回当前可用的授权源目录，不包含访问地址或凭证。
	Locations(context.Context) ([]storage.Location, error)
	// Directories 在已授权的源目录下按游标浏览一页直接子目录。
	Directories(context.Context, storage.Location, string) (storage.DirectoryPage, error)
	// CheckDirectory 只读校验录制的结构和分片，返回 Episode 数、机位数和目录修订。
	CheckDirectory(context.Context, storage.Location) (dataset.DirectoryCheck, error)
	// ValidateImport 在查询幂等回执前校验登记参数和当前读授权，不读取录制文件。
	ValidateImport(context.Context, dataset.DirectoryImport) error
	// PrepareImport 在回执事务外复核所选录制，保留待提交的名称和可选目录。
	PrepareImport(context.Context, dataset.DirectoryImport) (dataset.PreparedImport, error)
	// CommitImport 在回执事务中登记数据集；有目录时重新检查读授权，无目录则登记为待绑定。
	CommitImport(context.Context, dataset.PreparedImport) (string, error)
	// ValidateBinding 在查询回执前检查登记存在性及新位置的读授权。
	ValidateBinding(context.Context, string, dataset.DirectoryBinding) error
	// PrepareBinding 在事务外复核选定目录，只为仍待绑定的登记准备写入。
	PrepareBinding(context.Context, string, dataset.DirectoryBinding) (dataset.PreparedDirectory, error)
	// CommitBinding 在回执事务内重新检查读授权，仅允许待绑定登记完成一次绑定。
	CommitBinding(context.Context, string, dataset.PreparedDirectory) error
	// ValidateEditDirectory 在查询回执前校验名称、换绑参数及新目录读授权，不访问云端对象。
	ValidateEditDirectory(context.Context, dataset.Edit) error
	// PrepareEditDirectory 在事务外核对原目录并复核新录制，拒绝沿用过期的预检修订。
	PrepareEditDirectory(context.Context, string, dataset.Edit) (dataset.RecordingEdit, error)
	// CommitEditDirectory 在回执事务内确认新源授权，按原目录条件原子更新名称、绑定和 Episode 数。
	CommitEditDirectory(context.Context, string, dataset.RecordingEdit) error
	// UpdateMetadata 只修改共享登记名称和显示名称，不改变目录绑定。
	UpdateMetadata(context.Context, string, dataset.Metadata) error
	// Delete 删除共享登记及其结果索引，保留存储中的录制。
	Delete(context.Context, string) error
	// PreviewDataset 读取录制通道、容器摘要或一页 Episode；已发布结果按固定清单展示，不更新快照。
	PreviewDataset(context.Context, string, int) (dataset.Preview, error)
	PreviewDepth(context.Context, string, int, string, string) ([]byte, error)
	// PreviewTrajectory 按 Episode、索引修订和起始帧读取状态与动作。
	PreviewTrajectory(context.Context, string, int, string, int) (dataset.Trajectory, error)
	// PreviewVideo 返回指定机位的限时播放信息或经校验的托管文件。
	PreviewVideo(context.Context, string, dataset.VideoSelection) (dataset.VideoPlayback, error)
}

// DatasetHandler 提供控制台的共享数据集登记与浏览接口。
type DatasetHandler struct {
	service  datasetConsole
	receipts Receipts
}

// NewDatasetHandler 注入数据集服务与幂等回执。
func NewDatasetHandler(service datasetConsole, receipts Receipts) *DatasetHandler {
	return &DatasetHandler{service: service, receipts: receipts}
}

// datasetRegistered 是数据集写操作可安全重放的最小回执。
type datasetRegistered struct {
	ID string `json:"dataset_id"`
}

// List 返回当前工作台中匹配中英文名称的登记。
func (h *DatasetHandler) List(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	for key := range query {
		if (key != "q" && key != "after" && key != "kind") || len(query[key]) != 1 {
			Error(w, domain.Problem("INVALID_INPUT", "query", "数据集列表筛选参数无效"))
			return
		}
	}
	page, err := h.service.List(r.Context(), dataset.CatalogQuery{
		Search: strings.TrimSpace(query.Get("q")),
		After:  query.Get("after"),
		Kind:   query.Get("kind"),
	})
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, page)
}

// Detail 返回登记信息，读取状态由独立预览请求获得。
func (h *DatasetHandler) Detail(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Detail(r.Context(), r.PathValue("dataset_id"))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, item)
}

// datasetLocations 是目录选择控件使用的公开授权引用。
type datasetLocations struct {
	Items []storage.Location `json:"items"`
}

// Locations 返回可选目录根，不列举对象，也不返回访问地址。
func (h *DatasetHandler) Locations(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Locations(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, datasetLocations{Items: items})
}
