// 本文件为算子提供追加版本化报告的整包操作，报告内容由各算子定义。
package dataset

import (
	"fmt"
	"io/fs"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// AppendReport 在指定平台路径前缀下分配未占用的序号，保留输入文件及之前的报告。
func (bundle Bundle) AppendReport(prefix string, body []byte) (Bundle, error) {
	if !strings.HasPrefix(prefix, "pilas/") || !fs.ValidPath(prefix) || len(body) == 0 {
		return Bundle{}, domain.Problem("INVALID_DATASET_BUNDLE", "report", "算子报告路径或内容无效")
	}
	existing := make(map[string]bool, len(bundle.Files))
	result := Bundle{Files: make([]BundleFile, 0, len(bundle.Files)+1)}
	for _, file := range bundle.Files {
		existing[file.Path] = true
		result.Files = append(result.Files, BundleFile{Path: file.Path, Content: append([]byte(nil), file.Content...)})
	}
	for sequence := 1; ; sequence++ {
		name := fmt.Sprintf("%s-%06d.v1.json", prefix, sequence)
		if !existing[name] {
			result.Files = append(result.Files, BundleFile{Path: name, Content: append([]byte(nil), body...)})
			return result, nil
		}
	}
}
