// Package rosbag2 核对 rosbag2 清单引用的每个文件，不将容器数量当作 Episode 或消息数量。
package rosbag2

import (
	"maps"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"

	"gopkg.in/yaml.v3"
)

// Topic 描述清单声明的 ROS 2 话题，不根据文件数量推断消息数。
type Topic struct {
	Name     string `json:"name" yaml:"name"`
	Type     string `json:"type" yaml:"type"`
	Encoding string `json:"encoding" yaml:"serialization_format"`
	Samples  int64  `json:"samples" yaml:"-"`
}

// bagMetadata 只读取录制来源信息，其余可选字段由各 ROS 版本维护。
type bagMetadata struct {
	Information struct {
		Topics []struct {
			Topic Topic `yaml:"topic_metadata"`
			Count int64 `yaml:"message_count"`
		} `yaml:"topics_with_message_count"`
		Messages *int64   `yaml:"message_count"`
		Storage  string   `yaml:"storage_identifier"`
		Files    []string `yaml:"relative_file_paths"`
		Start    struct {
			Nanos *int64 `yaml:"nanoseconds_since_epoch"`
		} `yaml:"starting_time"`
		Duration struct {
			Nanos *int64 `yaml:"nanoseconds"`
		} `yaml:"duration"`
	} `yaml:"rosbag2_bagfile_information"`
}

// Metadata 仅返回录制清单明确声明的全局信息。
type Metadata struct {
	Topics     []Topic
	RecordedAt *time.Time
	DurationNS *int64
	Messages   *int64
}

// Parse 将录制根内的已读取分片与清单逐项对照，清单不能指定新的下载地址。
func Parse(body []byte, format string, verified map[string]bool) (Metadata, error) {
	files := maps.Clone(verified)
	var report Metadata
	var bag bagMetadata
	if yaml.Unmarshal(body, &bag) != nil {
		return Metadata{}, domain.Problem("INVALID_INPUT", "location", "ROS 2 录制清单格式错误")
	}
	info := bag.Information
	matches := info.Storage == "mcap" && format == "MCAP" || info.Storage == "sqlite3" && format == "SQLITE3"
	if !matches || len(files) == 0 || len(info.Files) != len(files) || info.Messages != nil && *info.Messages < 1 {
		return Metadata{}, domain.Problem("INVALID_INPUT", "location", "ROS 2 清单与录制容器不匹配")
	}
	for _, name := range info.Files {
		if !files[name] {
			return Metadata{}, domain.Problem("INVALID_INPUT", "location", "ROS 2 清单包含缺失或重复的分片")
		}
		delete(files, name)
	}
	if duration := info.Duration.Nanos; duration != nil && *duration > 0 {
		report.DurationNS = duration
	}
	if stamp := info.Start.Nanos; stamp != nil && *stamp > 0 {
		recorded := time.Unix(0, *stamp).UTC()
		if !recorded.After(time.Now().Add(5 * time.Minute)) {
			report.RecordedAt = &recorded
		}
	}
	for _, entry := range info.Topics {
		if entry.Count < 0 || entry.Topic.Name == "" || entry.Topic.Type == "" {
			return Metadata{}, domain.Problem("INVALID_INPUT", "location", "ROS 2 话题清单不完整")
		}
		entry.Topic.Samples = entry.Count
		report.Topics = append(report.Topics, entry.Topic)
	}
	report.Messages = info.Messages
	return report, nil
}
