// Package delivery 按交付目录核对写入，累计对象摘要和实际复用数。
package delivery

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// Writer 只能向授权的独立目录写入结果，不能修改读取授权。
type Writer interface {
	// Targets 列出结果根。
	Targets(context.Context, string) ([]storage.Location, error)
	// WriteResult 写入并核验单个文件，已存在且一致时返回 true。
	WriteResult(context.Context, string, storage.Location, string, []byte) (bool, error)
}

// Receipt 是无凭证的完整交付记录。
type Receipt struct {
	Bucket string `json:"bucket"`
	Prefix string `json:"prefix"`
	Files  int    `json:"files"`
	Reused int    `json:"reused"`
	Bytes  int64  `json:"bytes"`
}

// File 标记完整数据集所需的相对路径和内容摘要。
type File struct {
	Path   string `json:"path"`
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
}

// Transfer 只存在于本次请求，重入时由云端内容确认已完成的对象。
type Transfer struct {
	Root      storage.Location
	Workspace string
	Relative  string
	Subdir    string
	Files     []File
	Receipt   Receipt
	Writer    Writer
}

// Put 逐文件写入并记录已确认内容。
func (d *Transfer) Put(ctx context.Context, key string, data []byte) error {
	key = d.Subdir + key
	reused, err := d.Writer.WriteResult(ctx, d.Workspace, d.Root, d.Relative+key, data)
	if err != nil {
		return err
	}
	if reused {
		d.Receipt.Reused++
	}
	d.Receipt.Files++
	d.Receipt.Bytes += int64(len(data))
	d.Files = append(d.Files, File{
		Path:   key,
		Size:   len(data),
		SHA256: fmt.Sprintf("%x", sha256.Sum256(data)),
	})
	return nil
}
