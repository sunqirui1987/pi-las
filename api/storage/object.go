// 本文件定义对象修订及目录分页，具体协议由各存储实现处理。
package storage

// Object 固定一个对象键、内容指纹、上传时间和字节数，用于读取前后比对修订。
// PutTime 以自 Unix 纪元起的 100 纳秒为单位，保留来源记录的精度。
type Object struct {
	Key     string
	Hash    string
	PutTime int64
	Size    int64
}

// DirectoryPage 只暴露当前层子目录和用于翻页的游标。
type DirectoryPage struct {
	Prefixes []string `json:"prefixes"`
	Marker   string   `json:"marker,omitempty"`
}
