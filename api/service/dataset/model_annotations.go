// 本文件限定正式模型算子可以追加的数据集 sidecar，不改变 LeRobot 原文件。
package dataset

import (
	"fmt"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const modelAnnotationDirectory = "pilas/annotations/"

// AddModelLabels 复制完整 bundle，并在平台命名空间追加一层 JSON 标签清单。
// 下游 Write 会把 sidecar 与原 LeRobot 文件一同写入并回读，结构扫描忽略该显式扩展。
func (bundle Bundle) AddModelLabels(body []byte) (Bundle, error) {
	if len(body) == 0 {
		return Bundle{}, domain.Problem("INVALID_DATASET_BUNDLE", "annotation", "模型标签清单不能为空")
	}
	sequence := 1
	for _, file := range bundle.Files {
		if strings.HasPrefix(file.Path, modelAnnotationDirectory+"model-labels-") {
			sequence++
		}
	}
	name := fmt.Sprintf("%smodel-labels-%06d.v1.json", modelAnnotationDirectory, sequence)
	for _, file := range bundle.Files {
		if file.Path == name {
			return Bundle{}, domain.Problem("INVALID_DATASET_BUNDLE", "annotation", "模型标签清单不能覆盖已有文件")
		}
	}
	result := Bundle{Files: make([]BundleFile, 0, len(bundle.Files)+1)}
	for _, file := range bundle.Files {
		result.Files = append(result.Files, BundleFile{
			Path:    file.Path,
			Content: append([]byte(nil), file.Content...),
		})
	}
	result.Files = append(result.Files, BundleFile{Path: name, Content: append([]byte(nil), body...)})
	return result, nil
}
