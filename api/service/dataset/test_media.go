// 本文件管理单个在线测试文件的写入范围，不创建数据集或发起算子运行。
package dataset

import (
	"bytes"
	"context"
	"io"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// MaxTestMediaBytes 限制单次上传，与控制台同源代理保持一致。
const MaxTestMediaBytes = 256 << 20

// UploadTestMedia 只允许当前成员选择启用的录制根。写入不跨数据库事务，也不自动重发。
func (s *DatasetService) UploadTestMedia(ctx context.Context, connectionID string, media storage.TestMedia) (string, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return "", err
	}
	if media.Size <= 0 || media.Size > MaxTestMediaBytes {
		return "", domain.Problem("INVALID_INPUT", "file", "请选择非空文件，单个文件不能超过 256 MiB")
	}
	roots, err := s.storage.ReadLocations(ctx, identity.WorkspaceID)
	if err != nil {
		return "", err
	}
	for _, root := range roots {
		if root.ConnectionID != connectionID || !root.Valid() {
			continue
		}
		header := make([]byte, min(media.Size, 512))
		if _, err := io.ReadFull(media.Body, header); err != nil || !matchesTestMedia(media.Format, header) {
			return "", domain.Problem("INVALID_INPUT", "file", "文件不完整或格式不符，请选择 MP4、MOV、WebM、MCAP 或 CSV 文件")
		}
		media.Body = io.MultiReader(bytes.NewReader(header), media.Body)
		return s.storage.UploadTestMedia(ctx, identity.WorkspaceID, root, media)
	}
	return "", storage.NoReadRoute()
}

// matchesTestMedia 粗检容器头，完整解码和采样限制由对应算子检查。
func matchesTestMedia(format string, header []byte) bool {
	switch format {
	case "mp4", "mov":
		return len(header) >= 12 && string(header[4:8]) == "ftyp"
	case "webm":
		return bytes.HasPrefix(header, []byte{0x1a, 0x45, 0xdf, 0xa3})
	case "mcap":
		return bytes.HasPrefix(header, []byte("\x89MCAP0\r\n"))
	case "csv":
		return bytes.ContainsAny(header, ",;\t") && !bytes.ContainsAny(header, "\x00<>") && utf8.Valid(bytes.SplitN(header, []byte("\n"), 2)[0])
	default:
		return false
	}
}
