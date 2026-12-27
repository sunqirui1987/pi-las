package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// datasetConsole 提供控制台所需的登记、换绑和预览操作；准备阶段不写登记。
type datasetConsole interface {
	// List 按名称和格式筛选共享数据集登记，不读取存储对象。
	List(context.Context, string, dataset.Format) ([]dataset.Dataset, error)
	// Detail 读取指定登记的元数据；目录当前是否可读取由预览另行检查。
	Detail(context.Context, string) (dataset.Dataset, error)
	// Locations 返回当前可用的授权源目录，不包含访问地址或凭证。
	Locations(context.Context) ([]kodo.Location, error)
	// Directories 在已授权的源目录下按游标浏览一页直接子目录。
	Directories(context.Context, kodo.Location, string) (kodo.DirectoryPage, error)
	// CheckDirectory 只读校验录制的结构和分片，返回 Episode 数、大小提示和目录修订。
	CheckDirectory(context.Context, dataset.Registration) (dataset.DirectoryCheck, error)
	// ValidateDirectoryImport 在查询幂等回执前校验登记参数和当前读授权，不读取录制文件。
	ValidateDirectoryImport(context.Context, dataset.DirectoryImport) error
	// PrepareDirectory 在回执事务外复核录制结构；目录修订与预检不符时拒绝登记。
	PrepareDirectory(context.Context, dataset.DirectoryImport) (dataset.PreparedImport, error)
	// CommitImport 在回执事务中登记数据集；有目录时重新检查读授权，无目录则登记为待绑定。
	CommitImport(context.Context, dataset.PreparedImport) (string, error)
	// ValidateBinding 在查询回执前读取登记格式并检查新位置的读授权，返回用于复核的选择。
	ValidateBinding(context.Context, string, dataset.DirectoryBinding) (dataset.Registration, error)
	// PrepareBinding 在事务外复核选定目录，只为仍待绑定的登记准备写入。
	PrepareBinding(context.Context, string, dataset.DirectoryBinding, dataset.Registration) (dataset.PreparedImport, error)
	// CommitBinding 在回执事务内重新检查读授权，仅允许待绑定登记完成一次绑定。
	CommitBinding(context.Context, string, dataset.PreparedImport) error
	// ValidateEditDirectory 在查询回执前校验名称、换绑参数及新目录读授权，不访问云端对象。
	ValidateEditDirectory(context.Context, dataset.Edit) error
	// PrepareEditDirectory 在事务外核对原目录并复核新录制，拒绝沿用过期的预检修订。
	PrepareEditDirectory(context.Context, string, dataset.Edit) (dataset.RecordingEdit, error)
	// CommitEditDirectory 在回执事务内确认新源授权，按原目录条件原子更新名称、绑定和 Episode 数。
	CommitEditDirectory(context.Context, string, dataset.RecordingEdit) error
	// UpdateMetadata 只修改共享登记名称和显示名称，不改变目录绑定。
	UpdateMetadata(context.Context, string, dataset.Metadata) error
	// Delete 删除未被引用的共享登记，不删除存储中的对象。
	Delete(context.Context, string) error
	// PreviewDataset 读取一页 Episode；已发布结果按固定清单展示，不更新快照。
	PreviewDataset(context.Context, string, int) (dataset.Preview, error)
	// PreviewVideo 只返回指定修订中某个 Episode 的机位片段。
	PreviewVideo(context.Context, string, dataset.VideoSelection) ([]byte, error)
}

// datasetTargets 只提供预留输出目录所需的能力，不开放运行写回。
type datasetTargets interface {
	// Locations 返回当前启用的结果区，不传出凭证或访问地址。
	Locations(context.Context) ([]kodo.Location, error)
	// Validate 在查询回执前检查表单和当前结果区授权，拒绝已停用的连接。
	Validate(context.Context, dataset.TargetInput) error
	// Create 在回执事务中持锁分配并登记独立结果目录，返回标识，不创建云端对象。
	Create(context.Context, dataset.TargetInput) (string, error)
}

// DatasetHandler 提供控制台的共享数据集登记与浏览接口。
type DatasetHandler struct {
	service  datasetConsole
	targets  datasetTargets
	receipts Receipts
}

// NewDatasetHandler 注入数据集与结果目录服务。
func NewDatasetHandler(service datasetConsole, targets datasetTargets, receipts Receipts) *DatasetHandler {
	return &DatasetHandler{service: service, targets: targets, receipts: receipts}
}

// datasetList 是控制台过滤结果，不触发目录对象读取。
type datasetList struct {
	Items []dataset.Dataset `json:"items"`
}

// datasetRegistered 是数据集写操作可安全重放的最小回执。
type datasetRegistered struct {
	ID string `json:"dataset_id"`
}

// List 返回当前工作台中匹配中英文名称及格式的登记。
func (h *DatasetHandler) List(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	items, err := h.service.List(r.Context(), strings.TrimSpace(query.Get("q")), dataset.Format(query.Get("format")))
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, datasetList{Items: items})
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
	Items []kodo.Location `json:"items"`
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
