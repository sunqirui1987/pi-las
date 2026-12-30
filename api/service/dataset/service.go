// Package dataset 管理数据集登记、录制读取和结果预览，不直接调用算子。
package dataset

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Repository 以工作台范围持久化目录引用。
type Repository interface {
	// InsertWorkflowResult 登记固定结果与 Episode 标注。
	InsertWorkflowResult(context.Context, string, Dataset, ResultSnapshot) error
	// CheckWorkflowBinding 事务内验证录制目录仍是受理时的位置。
	CheckWorkflowBinding(context.Context, string, string, storage.Location) error
	// InsertDataset 在给定范围登记数据集引用，不创建或复制云对象。
	InsertDataset(context.Context, string, Dataset) error
	// UpdateDatasetMetadata 按范围和标识更新名称，不触碰目录绑定。
	UpdateDatasetMetadata(context.Context, string, string, Metadata) error
	// UpdateRecording 锁定新目录授权，按原位置原子更新名称、目录和 Episode 数。
	UpdateRecording(context.Context, string, string, RecordingEdit) error
	// DeleteDataset 删除指定登记。
	DeleteDataset(context.Context, string, string) error
	// BindDataset 仅填充尚未绑定的登记；并发绑定至多一项提交成功。
	BindDataset(context.Context, string, string, storage.Location, int) error
	// Dataset 按范围和标识读取登记，找不到时返回资源错误。
	Dataset(context.Context, string, string) (Dataset, error)
	// Datasets 按范围查询登记列表，可按名称筛选。
	Datasets(context.Context, string, string) ([]Dataset, error)
}

// Storage 录制读写不跨入数据库事务；每一次请求都重新核对目录授权。
type Storage interface {
	// UploadTestMedia 在授权根的独立子目录新增测试文件，只返回限时读取地址。
	UploadTestMedia(context.Context, string, storage.Location, storage.TestMedia) (string, error)
	// ObjectReader 按固定修订和字节上限读取录制对象。
	lerobot.ObjectReader
	// Verify 拒绝已替换或删除的对象。
	Verify(context.Context, string, storage.Location, storage.Object) error
	// ReadLocations 返回该范围当前可选的源目录和连接标识，不包含密钥。
	ReadLocations(context.Context, string) ([]storage.Location, error)
	// ListDirectories 分页浏览授权位置的直接子目录，游标只延续原目录的列举。
	ListDirectories(context.Context, string, storage.Location, string) (storage.DirectoryPage, error)
	// AuthorizeRead 检查当前位置的读授权，不下载对象正文。
	AuthorizeRead(context.Context, string, storage.Location) error
	// List 读取授权目录的一页对象修订和下一页游标，拒绝越界条目。
	List(context.Context, string, storage.Location, string) ([]storage.Object, string, error)
}

// DatasetService 装配目录访问与持久化，不拥有底层连接。
type DatasetService struct {
	repository Repository
	storage    Storage
	writer     ResultWriter
	videoSlots chan struct{}
}

// NewDatasetService 注入工作台仓储和读适配器；构造时不访问外部存储。
func NewDatasetService(repository Repository, storage Storage, writer ResultWriter) *DatasetService {
	return &DatasetService{
		repository: repository,
		writer:     writer,
		storage:    storage,
		videoSlots: make(chan struct{}, parallelPreviewVideos),
	}
}
