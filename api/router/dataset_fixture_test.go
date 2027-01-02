// 本文件提供共享 Parquet 分片的 LeRobot 索引夹具和显式的存储模拟。
package router_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
)

// datasetStorage 模拟分页、对象修订、存储中断和目录授权撤销；数据库仍使用真实 PostgreSQL。
type datasetStorage struct {
	// grants 用于通过管理路由动态创建授权的全目录验收。
	grants      *store.KodoRepository
	readRoot    *storage.Location
	resultOnce  sync.Once
	results     *deliveryBucket
	sourceMu    sync.RWMutex
	listed      atomic.Int32
	readCalls   atomic.Int32
	objectReads atomic.Int32
	offline     atomic.Bool
	revoked     atomic.Bool
	objects     []storage.Object
	bodies      map[string][]byte
}

// resultStorage 让同一模拟存储在重建路由后仍可核验七牛结果对象。
func (s *datasetStorage) resultStorage() *deliveryBucket {
	s.resultOnce.Do(func() { s.results = newManagedBucket(s) })
	return s.results
}

// episodeRow 对应 SDK 的 Episode 索引物理列。
type episodeRow struct {
	Tasks      []string `parquet:"tasks,list"`
	Index      int64    `parquet:"episode_index"`
	Length     int64    `parquet:"length"`
	Start      int64    `parquet:"dataset_from_index"`
	End        int64    `parquet:"dataset_to_index"`
	DataChunk  int64    `parquet:"data/chunk_index"`
	DataFile   int64    `parquet:"data/file_index"`
	VideoChunk int64    `parquet:"videos/cam/chunk_index"`
	VideoFile  int64    `parquet:"videos/cam/file_index"`
	From       float64  `parquet:"videos/cam/from_timestamp"`
	To         float64  `parquet:"videos/cam/to_timestamp"`
}

// taskRow 对应任务文本索引和编号。
type taskRow struct {
	Text  string `parquet:"__index_level_0__"`
	Index int64  `parquet:"task_index"`
}

// frameRow 对应带数值向量的轨迹行。
type frameRow struct {
	Episode int64     `parquet:"episode_index"`
	Frame   int64     `parquet:"frame_index"`
	Global  int64     `parquet:"index"`
	Task    int64     `parquet:"task_index"`
	Seconds float64   `parquet:"timestamp"`
	State   []float64 `parquet:"observation.state,list"`
	Action  []float64 `parquet:"action,list"`
}

// newEpisodeStorage 创建两个共享 Parquet 和视频引用的 Episode；不验证媒体解码。
func newEpisodeStorage(t *testing.T) *datasetStorage {
	t.Helper()
	return singleCameraStorage(t, []int{1, 2}, []byte("视频引用测试，不解码"))
}

const recordingFPS = 10

// singleCameraStorage 按各段帧数建立连续索引和轨迹，两种任务交替出现，共用一个视频分片。
func singleCameraStorage(t *testing.T, lengths []int, video []byte) *datasetStorage {
	t.Helper()
	tasks := []taskRow{
		{Text: "Pick up", Index: 0},
		{Text: "Place", Index: 1},
	}
	episodes := make([]episodeRow, len(lengths))
	var frames []frameRow
	for i, length := range lengths {
		task := tasks[i%len(tasks)]
		start := len(frames)
		episodes[i] = episodeRow{
			Tasks:  []string{task.Text},
			Index:  int64(i),
			Length: int64(length),
			Start:  int64(start),
			End:    int64(start + length),
			From:   float64(start) / recordingFPS,
			To:     float64(start+length) / recordingFPS,
		}
		for frame := range length {
			global := start + frame
			frames = append(frames, frameRow{
				Episode: int64(i),
				Frame:   int64(frame),
				Global:  int64(global),
				Task:    task.Index,
				Seconds: float64(frame) / recordingFPS,
				State:   []float64{float64(global)},
				Action:  []float64{float64(global)},
			})
		}
	}
	info := fmt.Sprintf(`{
		"codebase_version":"v3.0","fps":%d,"total_episodes":%d,"total_frames":%d,"total_tasks":%d,
		"data_path":"data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet",
		"video_path":"videos/{video_key}/chunk-{chunk_index:03d}/file-{file_index:03d}.mp4",
		"features":{
			"observation.state":{"dtype":"float64","shape":[1]},
			"action":{"dtype":"float64","shape":[1]},
			"cam":{"dtype":"video","shape":[3,32,32]}
		}
	}`, recordingFPS, len(episodes), len(frames), len(tasks))
	const root = "raw/episodes/"
	return storageFromBodies(map[string][]byte{
		root + "meta/info.json":                           []byte(info),
		root + "meta/tasks.parquet":                       parquetBytes(t, tasks),
		root + "meta/episodes/chunk-000/file-000.parquet": parquetBytes(t, episodes),
		root + "data/chunk-000/file-000.parquet":          parquetBytes(t, frames),
		root + "videos/cam/chunk-000/file-000.mp4":        video,
	})
}

// twoCameraRow 定义双机位共享分片的物理列，时间单位为秒。
type twoCameraRow struct {
	Index      int64   `parquet:"episode_index"`
	Length     int64   `parquet:"length"`
	Start      int64   `parquet:"dataset_from_index"`
	End        int64   `parquet:"dataset_to_index"`
	DataChunk  int64   `parquet:"data/chunk_index"`
	DataFile   int64   `parquet:"data/file_index"`
	FrontChunk int64   `parquet:"videos/observation.images.front/chunk_index"`
	FrontFile  int64   `parquet:"videos/observation.images.front/file_index"`
	FrontFrom  float64 `parquet:"videos/observation.images.front/from_timestamp"`
	FrontTo    float64 `parquet:"videos/observation.images.front/to_timestamp"`
	WristChunk int64   `parquet:"videos/observation.images.wrist/chunk_index"`
	WristFile  int64   `parquet:"videos/observation.images.wrist/file_index"`
	WristFrom  float64 `parquet:"videos/observation.images.wrist/from_timestamp"`
	WristTo    float64 `parquet:"videos/observation.images.wrist/to_timestamp"`
}

// twoCameraStorage 为绑定和换绑生成指定条数的独立索引，无需本机录制或云端账号。
func twoCameraStorage(t *testing.T, location storage.Location, count int) *datasetStorage {
	t.Helper()
	root := location.Prefix
	index := make([]twoCameraRow, count)
	frames := make([]frameRow, count)
	for i := range index {
		id := int64(i)
		from := float64(i) / 10
		to := float64(i+1) / 10
		index[i] = twoCameraRow{
			Index:     id,
			Length:    1,
			Start:     id,
			End:       id + 1,
			FrontFrom: from,
			FrontTo:   to,
			WristFrom: from,
			WristTo:   to,
		}
		frames[i] = frameRow{
			Episode: id,
			Global:  id,
			State:   []float64{0},
			Action:  []float64{1},
		}
	}
	info := fmt.Sprintf(`{
		"codebase_version":"v3.0", "fps":10, "total_episodes":%d, "total_frames":%d, "total_tasks":1,
		"data_path":"data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet",
		"video_path":"videos/{video_key}/chunk-{chunk_index:03d}/file-{file_index:03d}.mp4",
		"features":{
			"observation.state":{"dtype":"float64","shape":[1]},
			"action":{"dtype":"float64","shape":[1]},
			"observation.images.front":{"dtype":"video","shape":[3,8,8]},
			"observation.images.wrist":{"dtype":"video","shape":[3,8,8]}
		}
	}`, count, count)
	return storageFromBodies(map[string][]byte{
		root + "meta/info.json":                                         []byte(info),
		root + "meta/tasks.parquet":                                     parquetBytes(t, []taskRow{{Text: "Pick up"}}),
		root + "meta/episodes/chunk-000/file-000.parquet":               parquetBytes(t, index),
		root + "data/chunk-000/file-000.parquet":                        parquetBytes(t, frames),
		root + "videos/observation.images.front/chunk-000/file-000.mp4": []byte("前置机位索引测试"),
		root + "videos/observation.images.wrist/chunk-000/file-000.mp4": []byte("手腕机位索引测试"),
	})
}

// storageFromBodies 为测试分片生成可独立变更修订的对象清单。
func storageFromBodies(bodies map[string][]byte) *datasetStorage {
	fixture := &datasetStorage{bodies: bodies}
	for key, body := range bodies {
		fixture.objects = append(fixture.objects, storage.Object{Key: key, Hash: "fixture", Size: int64(len(body)), PutTime: 1})
	}
	return fixture
}

// parquetBytes 创建真实 Parquet 内容而不是模拟行解码。
func parquetBytes[T any](t *testing.T, rows []T) []byte {
	t.Helper()
	var body bytes.Buffer
	if err := parquet.Write(&body, rows); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}

// ReadStream 复用测试对象的长度与修订检查，模拟按流读取。
func (s *datasetStorage) ReadStream(ctx context.Context, workspace string, location storage.Location, object storage.Object, limit int64, consume func(io.Reader) error) error {
	body, err := s.ReadSmall(ctx, workspace, location, object, limit)
	if err != nil {
		return err
	}
	return consume(bytes.NewReader(body))
}

// ReadSmall 模拟 Kodo 的有界读取，按上传修订查找内容。
func (s *datasetStorage) ReadSmall(ctx context.Context, account string, location storage.Location, object storage.Object, limit int64) ([]byte, error) {
	s.objectReads.Add(1)
	if err := s.Verify(ctx, account, location, object); err != nil {
		return nil, err
	}
	s.sourceMu.RLock()
	defer s.sourceMu.RUnlock()
	body := s.bodies[object.Key]
	if len(body) == 0 || int64(len(body)) > limit {
		return nil, domain.Problem("STORAGE_UNAVAILABLE", "location", "测试对象无法读取")
	}
	return body, nil
}

// datasetRoot 是共享工作台的测试目录授权。
var datasetRoot = storage.Location{ConnectionID: "test", Bucket: "bucket", Prefix: "raw/"}

// ReadLocations 只向所属账号公开测试目录根。
func (s *datasetStorage) ReadLocations(_ context.Context, workspaceID string) ([]storage.Location, error) {
	if workspaceID != domain.WorkspaceID {
		return []storage.Location{}, nil
	}
	return []storage.Location{datasetRoot}, nil
}

// ListDirectories 用固定的录制树验证授权和目录翻页传递。
func (s *datasetStorage) ListDirectories(ctx context.Context, workspaceID string, location storage.Location, marker string) (storage.DirectoryPage, error) {
	if err := s.AuthorizeRead(ctx, workspaceID, location); err != nil {
		return storage.DirectoryPage{}, err
	}
	if location.Prefix == datasetRoot.Prefix && marker == "" {
		return storage.DirectoryPage{Prefixes: []string{location.Prefix + "episodes/"}, Marker: "next"}, nil
	}
	return storage.DirectoryPage{Prefixes: []string{}}, nil
}

// AuthorizeRead 校验工作空间、目录边界和当下的目录授权。
func (s *datasetStorage) AuthorizeRead(ctx context.Context, workspaceID string, location storage.Location) error {
	s.readCalls.Add(1)
	if s.grants != nil {
		_, err := s.grants.ReadConnection(ctx, workspaceID, location)
		return err
	}
	root := datasetRoot
	if s.readRoot != nil {
		root = *s.readRoot
	}
	if !s.revoked.Load() && workspaceID == domain.WorkspaceID && location.ConnectionID == root.ConnectionID && location.Bucket == root.Bucket && strings.HasPrefix(location.Prefix, root.Prefix) {
		return nil
	}
	return domain.Problem("NO_ALLOWED_ROUTE", "location", "未授权测试目录")
}

// List 每页返回一个匹配对象，以对象键为分页标记。
func (s *datasetStorage) List(ctx context.Context, workspaceID string, location storage.Location, marker string) ([]storage.Object, string, error) {
	s.sourceMu.RLock()
	defer s.sourceMu.RUnlock()
	if err := s.AuthorizeRead(ctx, workspaceID, location); err != nil {
		return nil, "", err
	}
	s.listed.Add(1)
	if s.offline.Load() {
		return nil, "", domain.Problem("STORAGE_UNAVAILABLE", "location", "测试存储暂时不可读")
	}
	var next storage.Object
	for _, object := range s.objects {
		if object.Key <= marker || !strings.HasPrefix(object.Key, location.Prefix) {
			continue
		}
		if next.Key == "" || object.Key < next.Key {
			next = object
		}
	}
	if next.Key == "" {
		return nil, "", nil
	}
	return []storage.Object{next}, next.Key, nil
}

// Verify 拒绝已被替换的测试对象。
func (s *datasetStorage) Verify(ctx context.Context, workspaceID string, location storage.Location, object storage.Object) error {
	s.sourceMu.RLock()
	defer s.sourceMu.RUnlock()
	if err := s.AuthorizeRead(ctx, workspaceID, location); err != nil {
		return err
	}
	for _, current := range s.objects {
		if current == object {
			return nil
		}
	}
	return domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "测试对象修订已改变")
}

// UploadTestMedia 模拟授权录制根的文件写入，不向七牛发送测试数据。
func (s *datasetStorage) UploadTestMedia(ctx context.Context, workspace string, root storage.Location, media storage.TestMedia) (string, error) {
	if err := s.AuthorizeRead(ctx, workspace, root); err != nil {
		return "", err
	}
	if root != datasetRoot || media.Format != "mp4" {
		return "", storage.NoReadRoute()
	}
	body, err := io.ReadAll(media.Body)
	if err != nil || int64(len(body)) != media.Size || !bytes.HasPrefix(body, []byte("0000ftyp")) {
		return "", domain.Problem("INVALID_INPUT", "file", "上传缺少文件头或正文")
	}
	return "https://fixture.example.test/video.mp4?token=private-test-token", nil
}

// ReadRange 模拟按指定对象修订读取有限字节区间。
func (s *datasetStorage) ReadRange(ctx context.Context, workspace string, location storage.Location, object storage.Object, offset, length int64) ([]byte, error) {
	data, err := s.ReadSmall(ctx, workspace, location, object, object.Size)
	if err != nil {
		return nil, err
	}
	if offset < 0 || length <= 0 || offset > int64(len(data))-length {
		return nil, storage.NoReadRoute()
	}
	return data[offset : offset+length], nil
}

// SampleVideoURL 不允许合成数据集冒充已发布的公开短片。
func (s *datasetStorage) SampleVideoURL(context.Context, string, storage.Location, storage.Object) (string, error) {
	return "", storage.NoReadRoute()
}

// PlaybackURL 模拟按单对象签名，保留测试目录以核对多来源追加后的选择。
func (s *datasetStorage) PlaybackURL(ctx context.Context, workspace string, location storage.Location, object storage.Object) (string, int64, error) {
	if err := s.Verify(ctx, workspace, location, object); err != nil {
		return "", 0, err
	}
	if !strings.HasPrefix(object.Key, location.Prefix+"videos/") || !strings.HasSuffix(object.Key, ".mp4") {
		return "", 0, storage.NoReadRoute()
	}
	return "https://media.test/" + object.Key + "?token=private-test-token", 1900000000, nil
}
