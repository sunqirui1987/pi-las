package main_test

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

const (
	publicDatasets      = "/v1/datasets"
	consoleDatasets     = "/internal/datasets"
	episodeRegistration = `{"name":"Episodes","format":"LEROBOT_V3","location":{"connection_id":"test","bucket":"bucket","prefix":"raw/episodes/"}}`
)

// TestDatasetSnapshot 验证预览、冻结和轨迹读取都使用同一份固定数据集修订。
func TestDatasetSnapshot(t *testing.T) {
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	objects := newEpisodeStorage(t)
	repo := store.NewDatasetRepository(store.NewDatabase(db))
	service := dataset.NewDatasetService(repo, objects)
	ctx := auth.WithIdentity(t.Context(), auth.Identity{WorkspaceID: domain.WorkspaceID, Actions: []string{authz.ReadDataset}})
	missing := datasetRoot
	missing.Prefix = "raw/missing/"
	if _, err := service.Preview(ctx, missing, dataset.LeRobotV3); err == nil {
		t.Fatal("缺少必需元数据的目录不能预览")
	}
	if _, err := service.Preview(ctx, datasetRoot, "VIDEO"); err == nil {
		t.Fatal("预览应拒绝非 LeRobot v3 格式")
	}
	root := datasetRoot
	root.Prefix = "raw/episodes/"
	preview, err := service.Preview(ctx, root, dataset.LeRobotV3)
	if err != nil || len(preview.Samples) != 2 || len(preview.Issues) != 0 {
		t.Fatalf("跨页预览应包含两条 Episode: %v", err)
	}
	for index, sample := range preview.Samples {
		if sample.Episode.Index != int64(index) || len(sample.Episode.Cameras) != 1 {
			t.Fatal("预览应包含 Episode 和相机索引")
		}
	}
	episodes := len(preview.Samples)
	item := dataset.Dataset{
		ID:       "ds_episodes",
		Name:     "Episodes",
		Source:   dataset.SourceKodo,
		Format:   dataset.LeRobotV3,
		Location: root,
		Episodes: &episodes,
	}
	if err := repo.InsertDataset(ctx, domain.WorkspaceID, item); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Dataset(ctx, "beta", item.ID); err == nil {
		t.Fatal("不得跨账号读取登记")
	}
	other := dataset.Dataset{ID: "ds_other", Name: "Other", DisplayName: "Episodes", Format: dataset.LeRobotV3, Source: dataset.SourceUnbound}
	if err := repo.InsertDataset(ctx, "beta", other); err != nil {
		t.Fatal(err)
	}
	items, err := service.List(ctx, "episodes", dataset.LeRobotV3)
	if err != nil || len(items) != 1 || items[0].ID != item.ID {
		t.Fatal("按显示名称过滤不能遗漏账号条件")
	}
	snapshot, err := service.Freeze(ctx, item.ID)
	if err != nil || len(snapshot.Members) != 2 {
		t.Fatal("完整快照应保留跨页成员")
	}
	if _, err := repo.Snapshot(ctx, "beta", snapshot.ID); err == nil {
		t.Fatal("不得跨账号恢复快照")
	}
	trajectory, err := service.ReadTrajectory(ctx, snapshot.ID, preview.Samples[1].ID)
	if err != nil || len(trajectory.Timestamps) != 2 || len(trajectory.TaskIndices) != 1 || trajectory.TaskIndices[0] != 1 || trajectory.InvalidVectors != 0 {
		t.Fatalf("第二条 Episode 未精确读取共享分片：%v", err)
	}
	if trajectory.Sample.Episode.Cameras[0].From != 0.1 {
		t.Fatal("轨迹读取必须返回所选 Episode 的独立视频区间")
	}
	if _, err := service.ReadTrajectory(ctx, snapshot.ID, "sample_missing"); err == nil {
		t.Fatal("轨迹读取不得回退到快照中的其他 Episode")
	}
	objects.objects = append(objects.objects, objects.objects[1])
	objects.objects[len(objects.objects)-1].Key = "raw/episodes/unreferenced.mp4"
	if current, err := repo.Snapshot(ctx, domain.WorkspaceID, snapshot.ID); err != nil || len(current.Members) != 2 {
		t.Fatal("冻结清单不得混入快照之后出现的新对象")
	}
	for index := range objects.objects {
		if objects.objects[index].Key == trajectory.Sample.Object.Key {
			objects.objects[index].PutTime++
		}
	}
	if _, err := service.ReadTrajectory(ctx, snapshot.ID, trajectory.Sample.ID); !dataset.IsRevisionChanged(err) {
		t.Fatal("固定 Episode 发生同名替换后不得返回混合修订")
	}
}
