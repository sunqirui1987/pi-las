// Package dataset 管理数据集登记、录制读取和结果预览，不直接调用算子。
package dataset

import (
	"context"
	"io"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Repository 以工作台范围持久化目录引用。
type Repository interface {
	// DepthTask 只按工作台内已发布的深度标注定位原始任务。
	DepthTask(context.Context, string, DepthSelection) (DepthTask, error)
	DepthPreview(context.Context, string, string) (entity.CloudFile, bool, error)
	SaveDepthPreview(context.Context, entity.DepthPreview) error
	// ConversionRepository 管理原始录制到标准文件的持久化状态。
	ConversionRepository
	// InsertWorkflowResult 登记固定来源与云端清单引用。
	InsertWorkflowResult(context.Context, string, Dataset, ResultIndex) error
	// CheckWorkflowBinding 事务内验证录制目录仍是受理时的位置。
	CheckWorkflowBinding(context.Context, string, InputRevision) error
	// ReplaceResult 在同一事务保存旧清单引用并更新当前登记。
	ReplaceResult(context.Context, string, InputRevision, ResultReplacement) error
	// LabelRevision 查询指定数据集已被替换的标注引用。
	LabelRevision(context.Context, string, string, string) (entity.CloudFile, bool, error)
	// InsertDataset 在给定范围登记数据集引用，不创建或复制云对象。
	InsertDataset(context.Context, string, Dataset) error
	// UpdateDatasetMetadata 按范围和标识更新名称，不触碰目录绑定。
	UpdateDatasetMetadata(context.Context, string, string, Metadata) error
	// UpdateRecording 锁定新目录授权，按原位置原子更新名称、目录和 Episode 数。
	UpdateRecording(context.Context, string, string, RecordingEdit) error
	// DeleteDataset 删除指定登记。
	DeleteDataset(context.Context, string, string) error
	// BindDataset 仅填充尚未绑定的登记；并发绑定至多一项提交成功。
	BindDataset(context.Context, string, string, storage.Location, int, string, Provenance, *int64) error
	// Dataset 按范围和标识读取登记，找不到时返回资源错误。
	Dataset(context.Context, string, string) (Dataset, error)
	// Datasets 按范围查询登记列表，可按名称筛选。
	Datasets(context.Context, string, CatalogScope) ([]Dataset, error)
	// HasPendingConversions 只检查筛选范围内是否仍有转换中的输入登记。
	HasPendingConversions(context.Context, string, CatalogScope) (bool, error)
}

// Storage 录制读写不跨入数据库事务；每一次请求都重新核对目录授权。
type Storage interface {
	// ReadStream 在固定修订下读取有界原件，回调结果需等待末次校验通过。
	ReadStream(context.Context, string, storage.Location, storage.Object, int64, func(io.Reader) error) error
	// PlaybackURL 核对授权和对象修订后签发短期播放地址并返回失效的 Unix 秒。
	PlaybackURL(context.Context, string, storage.Location, storage.Object) (string, int64, error)
	// SampleVideoURL 只对已核验的单条公开样例签发限时 HTTPS 地址。
	SampleVideoURL(context.Context, string, storage.Location, storage.Object) (string, error)
	// UploadTestMedia 在授权根的独立子目录新增测试文件，只返回限时读取地址。
	UploadTestMedia(context.Context, string, storage.Location, storage.TestMedia) (string, error)
	// ObjectReader 按固定修订和字节上限读取录制对象。
	lerobot.ObjectReader
	// Verify 拒绝已替换或删除的对象。
	Verify(context.Context, string, storage.Location, storage.Object) error
	// ReadRange 读取固定修订的有限字节区间，参数为偏移和长度。
	ReadRange(context.Context, string, storage.Location, storage.Object, int64, int64) ([]byte, error)
	// ReadLocations 返回该范围当前可选的源目录和连接标识，不包含密钥。
	ReadLocations(context.Context, string) ([]storage.Location, error)
	// ListDirectories 分页浏览授权位置的直接子目录，游标只延续原目录的列举。
	ListDirectories(context.Context, string, storage.Location, string) (storage.DirectoryPage, error)
	// AuthorizeRead 检查当前位置的读授权，不下载对象正文。
	AuthorizeRead(context.Context, string, storage.Location) error
	// List 读取授权目录的一页对象修订和下一页游标，拒绝越界条目。
	List(context.Context, string, storage.Location, string) ([]storage.Object, string, error)
}

// RecordingReader 仅提供已授权的封存录制索引，不负责设备控制。
type RecordingReader interface {
	// SharedFiles 列举当前共享录制的生成文件。
	SharedFiles(context.Context, string, string) ([]storage.Object, error)
	// SharedFile 按路径和修订读取指定文件。
	SharedFile(context.Context, string, string, storage.Object, int64) ([]byte, error)
}

// DatasetService 装配目录访问与持久化，不拥有底层连接。
type DatasetService struct {
	repository      Repository
	storage         Storage
	writer          ResultWriter
	recordings      RecordingReader
	indexes         indexCache
	videoSlots      chan struct{}
	trajectorySlots chan struct{}
}

// NewDatasetService 注入工作台仓储和读适配器；构造时不访问外部存储。
func NewDatasetService(repository Repository, storage Storage, writer ResultWriter, recordings RecordingReader) *DatasetService {
	return &DatasetService{
		repository:      repository,
		recordings:      recordings,
		writer:          writer,
		storage:         storage,
		videoSlots:      make(chan struct{}, parallelPreviewVideos),
		trajectorySlots: make(chan struct{}, 2),
	}
}
