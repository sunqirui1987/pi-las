// 本文件将封存目录作为只读对象提供给共享预览与工作流，个人下载另行校验所有者。
package capture

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// files 核对文件数量与安全路径，拒绝将残缺目录当成已完成的数据集。
func (s *Service) files(ctx context.Context, row entity.Capture) ([]entity.CaptureFile, error) {
	files, err := s.repo.Files(ctx, row)
	if err != nil {
		return nil, err
	}
	var manifest seal
	if json.Unmarshal(row.Manifest, &manifest) != nil || manifest.Format != entity.DatasetFormat || manifest.Files != len(files) || len(files) == 0 {
		return nil, conflict()
	}
	for _, file := range files {
		if !storage.ValidKey(file.Path) {
			return nil, conflict()
		}
	}
	return files, nil
}

// SharedFiles 只允许工作台内仍在共享的采集登记。工作流恢复时由已授权的快照提供工作台。
func (s *Service) SharedFiles(ctx context.Context, workspace, id string) ([]storage.Object, error) {
	row, err := s.repo.SharedRecording(ctx, workspace, id)
	if err != nil {
		return nil, err
	}
	files, err := s.files(ctx, row)
	if err != nil {
		return nil, err
	}
	objects := make([]storage.Object, 0, len(files))
	for _, file := range files {
		objects = append(objects, storage.Object{Key: id + "/" + file.Path, Hash: file.Digest, Size: file.Size})
	}
	return objects, nil
}

// SharedFile 复核工作台和当前共享关系，再按路径、大小与摘要读取。
func (s *Service) SharedFile(ctx context.Context, workspace, id string, object storage.Object, limit int64) ([]byte, error) {
	path, ok := strings.CutPrefix(object.Key, id+"/")
	if !ok || !storage.ValidKey(path) || object.Size <= 0 || object.Size > limit {
		return nil, conflict()
	}
	row, err := s.repo.SharedRecording(ctx, workspace, id)
	if err != nil {
		return nil, err
	}
	return s.repo.FileBody(ctx, entity.CaptureFile{
		WorkspaceID: workspace,
		RecordingID: row.ID,
		Path:        path,
		Digest:      object.Hash,
		Size:        object.Size,
	})
}

// Download 通过共享引用或个人归属授权，逐文件打包；历史录制仍按其实际编码下载。
func (s *Service) Download(ctx context.Context, id string, shared bool, start func(bool) io.Writer) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	var row entity.Capture
	if shared {
		row, err = s.repo.SharedRecording(ctx, actor.WorkspaceID, id)
	} else {
		row, err = s.repo.Recording(ctx, actor, id)
	}
	if err != nil {
		return err
	}

	if outputFormat(row) == entity.DatasetFormat {
		files, err := s.files(ctx, row)
		if err != nil {
			return err
		}
		archive := zip.NewWriter(start(true))
		for _, file := range files {
			data, err := s.repo.FileBody(ctx, file)
			if err != nil {
				return err
			}
			entry, err := archive.CreateHeader(&zip.FileHeader{Name: file.Path, Method: zip.Store})
			if err != nil {
				return err
			}
			if _, err := entry.Write(data); err != nil {
				return err
			}
		}
		return archive.Close()
	}
	out := start(false)
	emit := func(line []byte) error {
		_, err := out.Write(append(line, '\n'))
		return err
	}
	parts, err := s.repo.Parts(ctx, row)
	if err != nil {
		return err
	}
	if len(parts) != row.Parts {
		return domain.Problem("CONFLICT", "", "原始分片数量不符")
	}
	if err := emit(row.Declaration); err != nil {
		return err
	}
	for _, part := range parts {
		data, err := s.repo.Payload(ctx, part)
		if err != nil {
			return err
		}
		if err := emit(data); err != nil {
			return err
		}
	}
	return emit(row.Manifest)
}
