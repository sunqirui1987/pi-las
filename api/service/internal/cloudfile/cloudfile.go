// Package cloudfile 为设备采集和录制转换提供独立的云端对象存取，禁止将文件正文交给仓储。
package cloudfile

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Store 每次操作均复核完整结果根，不允许从来源目录借用写权限。
type Store interface {
	// Targets 只列出当前工作台允许写入的结果目录。
	Targets(context.Context, string) ([]storage.Location, error)
	// WriteResult 条件写入并回读校验，已存在的相同内容可直接复用。
	WriteResult(context.Context, string, storage.Location, string, []byte) (bool, error)
	// ReadResult 从固定授权根读取不超过指定字节数的对象。
	ReadResult(context.Context, string, storage.Location, string, int64) ([]byte, error)
}

// Target 只自动选择唯一启用的结果目录，不按排序猜测用户希望的目的地。
func Target(ctx context.Context, store Store, workspace string) (storage.Location, error) {
	if store != nil {
		roots, err := store.Targets(ctx, workspace)
		if err != nil {
			return storage.Location{}, err
		}
		if len(roots) == 1 && roots[0].Valid() && roots[0].Artifact == "" {
			return roots[0], nil
		}
	}
	return storage.Location{}, domain.Problem("NO_ALLOWED_ROUTE", "connection_id", "请管理员在平台存储中启用且仅启用一个七牛结果目录")
}

// Write 在业务事务外完成上传，只有经回读确认的对象才可登记。
func Write(ctx context.Context, store Store, workspace string, root storage.Location, key string, body []byte) (entity.CloudFile, error) {
	if len(body) == 0 || !storage.ValidKey(key) {
		return entity.CloudFile{}, domain.Problem("INVALID_INPUT", "file", "文件内容或路径无效")
	}
	if _, err := store.WriteResult(ctx, workspace, root, key, body); err != nil {
		return entity.CloudFile{}, err
	}
	return entity.CloudFile{
		ConnectionID: root.ConnectionID,
		Bucket:       root.Bucket,
		Prefix:       root.Prefix,
		ObjectKey:    key,
		Size:         int64(len(body)),
		Digest:       Digest(body),
	}, nil
}

// Read 按登记时的连接和目录读取，管理员更换根目录后不得切换到另一份同名对象。
func Read(ctx context.Context, store Store, workspace string, file entity.CloudFile) ([]byte, error) {
	root := storage.Location{
		ConnectionID: file.ConnectionID,
		Bucket:       file.Bucket,
		Prefix:       file.Prefix,
	}
	if store == nil || !root.Valid() || !storage.ValidKey(file.ObjectKey) || file.Size <= 0 || file.Size > 256<<20 {
		return nil, storage.NoReadRoute()
	}
	body, err := store.ReadResult(ctx, workspace, root, file.ObjectKey, file.Size)
	if err != nil {
		return nil, err
	}
	if int64(len(body)) != file.Size || Digest(body) != file.Digest {
		return nil, domain.Problem("CONFLICT", "file", "云端对象长度或摘要与登记不符")
	}
	return body, nil
}

// Digest 为分片去重和托管文件回读计算同一份 SHA-256 摘要。
func Digest(body []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(body))
}
