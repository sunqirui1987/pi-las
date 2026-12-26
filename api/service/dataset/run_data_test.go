// 本文件验证运行数据的路径边界和可持久化阶段协议。
package dataset

import (
	"encoding/json"
	"testing"

	"github.com/sunqirui1987/pi-las/api/kodo"
)

// TestNormalizeBundleRejectsUnsafePaths 确保算子不能借 bundle 写出数据集根。
func TestNormalizeBundleRejectsUnsafePaths(t *testing.T) {
	paths := []string{"../secret", "/absolute", "dir/../secret", "dir\\secret", "dir/"}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			_, err := normalizeBundle(Bundle{Files: []BundleFile{{Path: path, Content: []byte("x")}}})
			if err == nil {
				t.Fatal("不安全路径未被拒绝")
			}
		})
	}
}

// TestNormalizeBundleRejectsDuplicateAndLimit 验证重复对象和 32 MiB 上限。
func TestNormalizeBundleRejectsDuplicateAndLimit(t *testing.T) {
	duplicate := Bundle{Files: []BundleFile{{Path: "meta/info.json", Content: []byte("a")}, {Path: "meta/info.json", Content: []byte("b")}}}
	if _, err := normalizeBundle(duplicate); err == nil {
		t.Fatal("重复路径未被拒绝")
	}
	oversized := Bundle{Files: []BundleFile{{Path: "data.bin", Content: make([]byte, MaxBundleBytes+1)}}}
	if _, err := normalizeBundle(oversized); err == nil {
		t.Fatal("超限 bundle 未被拒绝")
	}
}

// TestRunOutputJSONRoundTrip 确保节点检查点能无损保存 TARGET 和对象修订。
func TestRunOutputJSONRoundTrip(t *testing.T) {
	output := RunOutput{
		Dataset:  Dataset{ID: "ds_result", Name: "out_0123456789abcdef0123456789abcdef", Source: SourceKodo, Format: LeRobotV3, Location: kodo.Location{ConnectionID: "result", Bucket: "bucket", Prefix: "root/_runs/out_0123456789abcdef0123456789abcdef/lease_0123456789abcdef0123456789abcdef/"}},
		Snapshot: Snapshot{ID: "snap_result", DatasetID: "ds_result", Members: []Sample{}, Objects: []kodo.Object{{Key: "key", Hash: "hash", PutTime: 1, Size: 1}}},
		Objects:  []kodo.Object{{Key: "key", Hash: "hash", PutTime: 1, Size: 1}},
		Target:   TargetPin{DatasetID: "ds_target", Format: LeRobotV3, Location: kodo.Location{ConnectionID: "result", Bucket: "bucket", Prefix: "root/"}},
		OutputID: "out_0123456789abcdef0123456789abcdef",
		Attempt:  "lease_0123456789abcdef0123456789abcdef",
	}
	body, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	var restored RunOutput
	if err := json.Unmarshal(body, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.OutputID != output.OutputID || restored.Attempt != output.Attempt || restored.Dataset.Location != output.Dataset.Location || len(restored.Objects) != 1 || restored.Snapshot.ID != output.Snapshot.ID {
		t.Fatal("运行阶段 JSON 往返丢失字段")
	}
}
