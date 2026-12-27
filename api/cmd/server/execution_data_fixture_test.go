// 本文件加载共享执行路径使用的固定 LeRobot 夹具。
package main_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunqirui1987/pi-las/api/kodo"
)

var testResultRoot = kodo.Location{ConnectionID: "result", Bucket: "bucket", Prefix: "results/"}

// loadExecutionRecording 将指定数据集目录装入测试存储授权根之下。
func loadExecutionRecording(t *testing.T, root string) *datasetStorage {
	t.Helper()
	storage := &datasetStorage{bodies: map[string][]byte{}}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		key := "raw/episodes/" + filepath.ToSlash(name)
		storage.bodies[key] = body
		storage.objects = append(storage.objects, kodo.Object{Key: key, Hash: "source-fixture", Size: int64(len(body)), PutTime: 1})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return storage
}
