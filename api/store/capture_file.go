// 本文件只访问已授权录制下的 LeRobot 文件，索引查询不加载大文件。
package store

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// SaveFiles 在录制结算事务内逐文件插入，任一写入失败即回滚封存与回执。
func (r *CaptureRepository) SaveFiles(ctx context.Context, files []entity.CaptureFile) error {
	if !r.database.InTransaction(ctx) {
		return domain.Problem("INTERNAL_ERROR", "", "封存缺少事务")
	}
	for i := range files {
		if err := r.database.Session(ctx).Create(&files[i]).Error; err != nil {
			return databaseError("保存采集数据集文件", err)
		}
	}
	return nil
}

// Files 以稳定路径顺序列举单条封存录制，供预览与下载共用。
func (r *CaptureRepository) Files(ctx context.Context, row entity.Capture) ([]entity.CaptureFile, error) {
	var files []entity.CaptureFile
	err := r.database.Session(ctx).Omit("body").Where("workspace_id = ? AND recording_id = ?", row.WorkspaceID, row.ID).Order("path").Find(&files).Error
	if err != nil {
		return nil, databaseError("列举采集数据集文件", err)
	}
	return files, nil
}

// FileBody 只返回与索引修订和大小一致的文件。
func (r *CaptureRepository) FileBody(ctx context.Context, file entity.CaptureFile) ([]byte, error) {
	var row entity.CaptureFile
	err := r.database.Session(ctx).Select("body").Where("workspace_id = ? AND recording_id = ? AND path = ? AND digest = ?", file.WorkspaceID, file.RecordingID, file.Path, file.Digest).Take(&row).Error
	if err != nil {
		return nil, databaseError("读取采集数据集文件", err)
	}
	if int64(len(row.Body)) != file.Size || fmt.Sprintf("%x", sha256.Sum256(row.Body)) != file.Digest {
		return nil, domain.Problem("CONFLICT", "", "录制文件摘要不符")
	}
	return row.Body, nil
}
