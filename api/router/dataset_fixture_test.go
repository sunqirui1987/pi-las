// 本文件提供共享 Parquet 分片的 LeRobot 索引夹具和显式的存储模拟。
package router_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// datasetStorage 模拟分页、对象修订、存储中断和目录授权撤销；数据库仍使用真实 PostgreSQL。
type datasetStorage struct {
	readRoot  *storage.Location
	sourceMu  sync.RWMutex
	listed    atomic.Int32
	readCalls atomic.Int32
	offline   atomic.Bool
	revoked   atomic.Bool
	objects   []storage.Object
	bodies    map[string][]byte
}

// episodeRow 对应 SDK 的 Episode 索引物理列。
type episodeRow struct {
	Index      int64   `parquet:"episode_index"`
	Length     int64   `parquet:"length"`
	Start      int64   `parquet:"dataset_from_index"`
	End        int64   `parquet:"dataset_to_index"`
	DataChunk  int64   `parquet:"data/chunk_index"`
	DataFile   int64   `parquet:"data/file_index"`
	VideoChunk int64   `parquet:"videos/cam/chunk_index"`
	VideoFile  int64   `parquet:"videos/cam/file_index"`
	From       float64 `parquet:"videos/cam/from_timestamp"`
	To         float64 `parquet:"videos/cam/to_timestamp"`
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
	root := "raw/episodes/"
	bodies := map[string][]byte{
		root + "meta/info.json":     []byte(`{"codebase_version":"v3.0","fps":10,"total_episodes":2,"total_frames":3,"total_tasks":2,"data_path":"data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet","video_path":"videos/{video_key}/chunk-{chunk_index:03d}/file-{file_index:03d}.mp4","features":{"observation.state":{"dtype":"float64","shape":[1]},"action":{"dtype":"float64","shape":[1]},"cam":{"dtype":"video","shape":[3,8,8]}}}`),
		root + "meta/tasks.parquet": parquetBytes(t, []taskRow{{Text: "Pick up", Index: 0}, {Text: "Place", Index: 1}}),
		root + "meta/episodes/chunk-000/file-000.parquet": parquetBytes(t, []episodeRow{
			{Index: 0, Length: 1, Start: 0, End: 1, From: 0, To: 0.1},
			{Index: 1, Length: 2, Start: 1, End: 3, From: 0.1, To: 0.3},
		}),
		root + "data/chunk-000/file-000.parquet": parquetBytes(t, []frameRow{
			{Episode: 0, Task: 0, State: []float64{0}, Action: []float64{0}},
			{Episode: 1, Global: 1, Task: 1, State: []float64{1}, Action: []float64{1}},
			{Episode: 1, Frame: 1, Global: 2, Task: 1, Seconds: 0.1, State: []float64{2}, Action: []float64{2}},
		}),
		root + "videos/cam/chunk-000/file-000.mp4": []byte("视频引用测试，不解码"),
	}
	return storageFromBodies(bodies)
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

// ReadSmall 模拟 Kodo 的有界读取，按上传修订查找内容。
func (s *datasetStorage) ReadSmall(ctx context.Context, account string, location storage.Location, object storage.Object, limit int64) ([]byte, error) {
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
func (s *datasetStorage) AuthorizeRead(_ context.Context, workspaceID string, location storage.Location) error {
	s.readCalls.Add(1)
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
