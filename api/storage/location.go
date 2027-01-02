// Package storage 定义对象存储共用的目录、对象修订及授权错误，不持有连接或凭证。
package storage

import (
	"strings"
	"unicode"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// Location 是对已授权空间和目录的引用，不含访问凭证。
type Location struct {
	// Artifact 仅由服务端固定，指向工作台内已转换的录制修订，不参与云端寻址。
	Artifact     string `json:"artifact,omitempty"`
	ConnectionID string `json:"connection_id"`
	Bucket       string `json:"bucket"`
	Prefix       string `json:"prefix"`
}

// Purpose 区分工作台录制来源与独立配置的结果存储。
type Purpose string

const (
	// Recording 标识供数据集登记和预览的录制来源。
	Recording Purpose = "recording"
	// Result 标识独立配置的结果存储。
	Result Purpose = "result"
)

// Valid 校验目录引用，避免路径被存储网关规范化成另一个目录。
func (l Location) Valid() bool {
	return l.ConnectionID != "" && l.Bucket != "" && len(l.Prefix) <= 1024 &&
		strings.HasSuffix(l.Prefix, "/") && ValidKey(strings.TrimSuffix(l.Prefix, "/"))
}

// ValidKey 拒绝空、点路径和反斜线等存在代理解释差异的键。
func ValidKey(key string) bool {
	if strings.Contains(key, "\\") || strings.ContainsFunc(key, unicode.IsControl) {
		return false
	}
	for _, segment := range strings.Split(key, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// NoReadRoute 返回不披露其他工作台配置的拒绝响应。
func NoReadRoute() error {
	return domain.Problem("NO_ALLOWED_ROUTE", "location", "没有获准的目录读取路径")
}

// CaptureLocation 仅由服务端根据共享登记生成，不能用作云目录登记或客户端自选存储。
func CaptureLocation(datasetID string) Location {
	return Location{ConnectionID: "pilas-capture", Bucket: "recordings", Prefix: datasetID + "/"}
}

// CaptureDataset 识别托管录制的单段登记编号，具体权限由共享引用校验。
func (l Location) CaptureDataset() (string, bool) {
	id := strings.TrimSuffix(l.Prefix, "/")
	return id, l == CaptureLocation(id) && l.Valid() && !strings.Contains(id, "/")
}

// Original 返回实际授权的存储目录，产物编号只在服务内部传递。
func (l Location) Original() Location {
	l.Artifact = ""
	return l
}

// CapturePrefix 只使用服务端签发的录制编号，隔离不同设备的云端对象。
func CapturePrefix(recordingID string) string {
	return RecordPrefix + "captures/" + recordingID + "/"
}
