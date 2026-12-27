// 本文件固定完整的来源修订，并在使用快照时复查工作台权限与对象。
package dataset

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// Snapshot 固定位置、完整成员、对象及其修订。
type Snapshot struct {
	ID        string        `json:"snapshot_id"`
	DatasetID string        `json:"dataset_id"`
	Location  kodo.Location `json:"-"`
	Members   []Sample      `json:"members"`
	Objects   []kodo.Object `json:"objects"`
}

// Freeze 收齐并校验可读成员后才保存快照；不在数据库事务内列举对象。
// LeRobot v3 按 Episode 冻结；目录索引无效时不保存部分清单。
func (s *DatasetService) Freeze(ctx context.Context, datasetID string) (Snapshot, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return Snapshot{}, err
	}
	item, err := s.repository.Dataset(ctx, identity.WorkspaceID, datasetID)
	if err != nil {
		return Snapshot{}, err
	}
	if err := item.RequireReadable(); err != nil {
		return Snapshot{}, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	if item.PublishedSnapshotID != "" {
		return s.readPublishedSnapshot(read, identity.WorkspaceID, item)
	}
	objects, err := s.listObjects(read, identity.WorkspaceID, item.Location)
	if err != nil {
		return Snapshot{}, err
	}
	members, err := scanEpisodes(read, s.storage, identity.WorkspaceID, item.Location, objects)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{ID: domain.ID("snap_"), DatasetID: item.ID, Location: item.Location, Members: members, Objects: objects}
	// 冻结时复查所有分片，避免固定列举期间变化的目录。
	if err := s.verifyMembers(read, identity.WorkspaceID, item.Location, snapshot.Members); err != nil {
		return Snapshot{}, err
	}
	if err := s.repository.InsertSnapshot(ctx, identity.WorkspaceID, snapshot); err != nil {
		return Snapshot{}, err
	}
	return snapshot, nil
}

// readPublishedSnapshot 只允许读取发布时的对象修订，不将后来改写的目录变成新快照。
func (s *DatasetService) readPublishedSnapshot(ctx context.Context, workspaceID string, item Dataset) (Snapshot, error) {
	if err := s.storage.AuthorizeRead(ctx, workspaceID, item.Location); err != nil {
		return Snapshot{}, err
	}
	snapshot, err := loadPublishedSnapshot(ctx, s.repository, workspaceID, item)
	if err != nil {
		return Snapshot{}, err
	}
	for _, object := range snapshot.Objects {
		if err := s.storage.Verify(ctx, workspaceID, item.Location, object); err != nil {
			return Snapshot{}, err
		}
	}
	return snapshot, nil
}

// snapshotReader 仅按范围和标识查询不可变清单。
type snapshotReader interface {
	// Snapshot 按给定范围读取指定快照及其固定成员，不重新列举云端目录。
	Snapshot(context.Context, string, string) (Snapshot, error)
}

// loadPublishedSnapshot 复查发布指针与数据集一致，避免跨数据集使用其他快照。
func loadPublishedSnapshot(ctx context.Context, reader snapshotReader, workspaceID string, item Dataset) (Snapshot, error) {
	snapshot, err := reader.Snapshot(ctx, workspaceID, item.PublishedSnapshotID)
	if err != nil {
		return Snapshot{}, err
	}
	if snapshot.DatasetID != item.ID || snapshot.Location != item.Location {
		return Snapshot{}, revisionConflict()
	}
	return snapshot, nil
}

// verifyMembers 对相同对象只查一次修订，避免重复请求存储。
func (s *DatasetService) verifyMembers(ctx context.Context, workspaceID string, location kodo.Location, members []Sample) error {
	verified := make(map[kodo.Object]bool)
	for _, member := range members {
		for _, object := range member.objects() {
			if verified[object] {
				continue
			}
			if err := s.storage.Verify(ctx, workspaceID, location, object); err != nil {
				return err
			}
			verified[object] = true
		}
	}
	return nil
}

// verifySample 检查 Episode 索引和所有分片仍与快照一致。
func verifySample(ctx context.Context, reader recordingEvidenceReader, workspaceID string, location kodo.Location, sample Sample) error {
	for _, object := range sample.objects() {
		if err := reader.Verify(ctx, workspaceID, location, object); err != nil {
			return err
		}
	}
	return nil
}

// objects 列出作为同一次修订读取的所有快照对象。
func (sample Sample) objects() []kodo.Object {
	objects := []kodo.Object{sample.Object}
	return append(objects, sample.Parts...)
}

// sampleFor 以目录和 Episode 编号生成标识；对象变化只影响修订摘要。
func sampleFor(location kodo.Location, index int64, object kodo.Object, parts []kodo.Object) Sample {
	identity := fmt.Sprintf("%q/%q/%q/%d", location.ConnectionID, location.Bucket, location.Prefix, index)
	revision := fmt.Sprintf("%s/%q/%q/%d/%d", identity, object.Key, object.Hash, object.PutTime, object.Size)
	for _, part := range parts {
		revision += fmt.Sprintf("/%q/%q/%d/%d", part.Key, part.Hash, part.PutTime, part.Size)
	}
	return Sample{
		Parts:    parts,
		ID:       fmt.Sprintf("sample_%x", sha256.Sum256([]byte(identity))),
		Revision: fmt.Sprintf("%x", sha256.Sum256([]byte(revision))),
		Object:   object,
	}
}
