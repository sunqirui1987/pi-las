// 本文件管理标准文件，读取时同时匹配工作台、原录制、产物修订和文件摘要。
package store

import (
	"context"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// saveDatasetFiles 只提交已回读的云端引用，调用方持有本次发布事务。
func saveDatasetFiles(db *gorm.DB, job dataset.ConversionJob, files map[string]entity.CloudFile) error {
	for path, ref := range files {
		if !storage.ValidKey(path) {
			return conversionConflict()
		}
		file := entity.DatasetFile{
			WorkspaceID:  job.Workspace,
			TaskRevision: job.Revision,
			Path:         path,
			CloudFile:    ref,
		}
		if err := db.Create(&file).Error; err != nil {
			return databaseError("保存标准数据集文件", err)
		}
	}
	return nil
}

// convertedFiles 只允许按转换时的原始目录引用已就绪文件，不能挪用其他目录的产物。
func (r *DatasetRepository) convertedFiles(ctx context.Context, workspace string, loc storage.Location) *gorm.DB {
	db := r.database.Session(ctx)
	source := db.Model(&entity.Recording{}).Select("revision").
		Where("workspace_id = ? AND revision = ? AND connection_id = ? AND bucket = ? AND prefix = ?", workspace, loc.Artifact, loc.ConnectionID, loc.Bucket, loc.Prefix)
	ready := db.Model(&entity.ConversionTask{}).Select("revision").
		Where("workspace_id = ? AND state = ? AND revision IN (?)", workspace, dataset.Ready, source)
	return db.Model(&entity.DatasetFile{}).Where("workspace_id = ? AND revision IN (?)", workspace, ready)
}

// ConversionFiles 不传送大文件正文，将原始清单与每个派生文件摘要一同纳入样本修订。
func (r *DatasetRepository) ConversionFiles(ctx context.Context, workspace string, loc storage.Location) ([]storage.Object, error) {
	var rows []entity.DatasetFile
	if err := r.convertedFiles(ctx, workspace, loc).Select("path", "size", "digest").Order("path").Find(&rows).Error; err != nil {
		return nil, databaseError("列举标准文件", err)
	}
	if len(rows) == 0 {
		return nil, conversionConflict()
	}
	objects := make([]storage.Object, 0, len(rows))
	for _, row := range rows {
		objects = append(objects, storage.Object{
			Key:  loc.Prefix + row.Path,
			Size: row.Size,
			Hash: loc.Artifact + "-" + row.Digest,
		})
	}
	return objects, nil
}

// ConversionFile 复核就绪状态和对象修订，只返回读取所需的云端定位。
func (r *DatasetRepository) ConversionFile(ctx context.Context, workspace string, loc storage.Location, obj storage.Object) (entity.CloudFile, error) {
	path, ok := strings.CutPrefix(obj.Key, loc.Prefix)
	if !ok || !storage.ValidKey(path) {
		return entity.CloudFile{}, conversionConflict()
	}
	var file entity.DatasetFile
	err := r.convertedFiles(ctx, workspace, loc).Where("path = ? AND size = ?", path, obj.Size).Take(&file).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return entity.CloudFile{}, conversionConflict()
	}
	if err != nil {
		return entity.CloudFile{}, databaseError("读取标准文件索引", err)
	}
	if loc.Artifact+"-"+file.Digest != obj.Hash {
		return entity.CloudFile{}, conversionConflict()
	}
	return file.CloudFile, nil
}

// releaseArtifacts 仅回收失去最后一个引用的派生文件索引。行锁串行化同一修订的并发释放，外键保护新引用。
func (r *DatasetRepository) releaseArtifacts(ctx context.Context, workspace string, row entity.Dataset, ids []string) error {
	if row.ArtifactID != nil {
		ids = append(ids, *row.ArtifactID)
	}
	if len(ids) == 0 {
		return nil
	}
	db := r.database.Session(ctx)
	var locked []entity.ConversionTask
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("revision").
		Where("workspace_id = ? AND revision IN ?", workspace, ids).Order("revision").Find(&locked).Error
	if err != nil {
		return databaseError("锁定标准文件引用", err)
	}
	for _, task := range locked {
		registrations := db.Model(&entity.Dataset{}).Select("id").Where("workspace_id = ? AND artifact_id = ?", workspace, task.Revision)
		versions := db.Model(&entity.DatasetVersionSource{}).Select("dataset_id").Where("workspace_id = ? AND artifact_id = ?", workspace, task.Revision)
		result := db.Where("workspace_id = ? AND revision = ?", workspace, task.Revision).
			Where("NOT EXISTS (?) AND NOT EXISTS (?)", registrations, versions).Delete(&entity.Recording{})
		if result.Error != nil {
			return databaseError("回收未引用的标准文件", result.Error)
		}
	}
	return nil
}
