// 本文件为已在存储边界核验过修订的数据包提供内存读取，不执行授权或存储操作。
package dataset

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/kodo"
)

// bundleReader 只读同一个固定位置下的一份清单及对应正文。
type bundleReader struct {
	location kodo.Location
	bodies   map[string][]byte
	objects  map[string]kodo.Object
}

// newBundleReader 核对正文与清单的路径和大小，拒绝缺失、额外或重复对象。
// 云端修订由获取数据包的存储调用核验，这里不把七牛修订号当作本地摘要。
func newBundleReader(location kodo.Location, files []kodo.RunFile, objects []kodo.Object) (*bundleReader, error) {
	if !location.Valid() || len(files) != len(objects) {
		return nil, revisionConflict()
	}
	bodies := make(map[string][]byte, len(files))
	for _, file := range files {
		key := location.Prefix + file.Path
		if _, exists := bodies[key]; exists || !safeBundlePath(file.Path) {
			return nil, revisionConflict()
		}
		bodies[key] = file.Content
	}
	indexed := make(map[string]kodo.Object, len(objects))
	for _, object := range objects {
		body, ok := bodies[object.Key]
		if _, exists := indexed[object.Key]; exists || !ok || object.Size <= 0 || int64(len(body)) != object.Size {
			return nil, revisionConflict()
		}
		indexed[object.Key] = object
	}
	return &bundleReader{location: location, bodies: bodies, objects: indexed}, nil
}

// Verify 核对内存对象引用；不访问七牛，调用方已通过固定位置授权。
func (r *bundleReader) Verify(ctx context.Context, _ string, location kodo.Location, object kodo.Object) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	actual, ok := r.objects[object.Key]
	if location != r.location || !ok || actual != object {
		return revisionConflict()
	}
	return nil
}

// ReadSmall 返回固定对象正文，上限以字节计；调用方只读正文。
func (r *bundleReader) ReadSmall(ctx context.Context, workspaceID string, location kodo.Location, object kodo.Object, maxBytes int64) ([]byte, error) {
	if err := r.Verify(ctx, workspaceID, location, object); err != nil {
		return nil, err
	}
	if object.Size > maxBytes {
		return nil, invalidDataset("运行数据对象超过读取上限")
	}
	return r.bodies[object.Key], nil
}
