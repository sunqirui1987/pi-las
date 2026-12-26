// 本文件通过独立入口访问系统分配的算子测试目录，不进入普通源授权查询。
package kodo

import (
	"context"
	"regexp"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// TestDirectory 是正式结果区下保留给测试的顶级子目录。
const TestDirectory = "_operator_tests/"

var testDirectory = regexp.MustCompile(`^mt_[0-9a-f]{32}/lease_[0-9a-f]{32}/$`)

// IsTestLocation 只接受由服务分配的测试与租约编号，不授予父级或同级目录访问。
func IsTestLocation(root, location Location) bool {
	if !location.Valid() || root.Bucket != location.Bucket || root.ConnectionID != location.ConnectionID {
		return false
	}
	path, ok := strings.CutPrefix(location.Prefix, root.Prefix+TestDirectory)
	return ok && testDirectory.MatchString(path)
}

// TestGrants 由数据库按测试专用前缀检查现时管理员权限及结果区授权。
type TestGrants interface {
	// TestConnection 重新检查原管理员和测试结果区权限，只返回测试专用前缀的存储连接。
	TestConnection(context.Context, string, Location) (Connection, error)
}

// testGrants 复用受控对象请求；不得枚举普通数据集选择器中的存储连接。
type testGrants struct {
	grants TestGrants
}

// ReadLocations 不投影测试授权。
func (g testGrants) ReadLocations(context.Context, string) ([]Location, error) {
	return nil, NoReadRoute()
}

// ReadConnection 转到独立的测试授权查询，禁止混用普通读源授权。
func (g testGrants) ReadConnection(ctx context.Context, project string, loc Location) (Connection, error) {
	return g.grants.TestConnection(ctx, project, loc)
}

// TestClient 只给测试服务内部使用；浏览器不能提交对象键或测试存储凭证。
type TestClient struct {
	*Client
}

// NewTestClient 构造使用专用授权的读写客户端。
func NewTestClient(grants TestGrants) *TestClient {
	return &TestClient{Client: NewClient(testGrants{grants: grants})}
}

// Put 仅在当前获准的隔离目录内新增对象，不覆盖已有内容。
func (c *TestClient) Put(ctx context.Context, project string, loc Location, key string, body []byte) (Object, error) {
	if !strings.HasPrefix(key, loc.Prefix) || !validKey(key) || len(key) > 1000 || len(body) == 0 {
		return Object{}, domain.Problem("INVALID_INPUT", "object", "测试结果对象路径无效")
	}
	grant, err := c.connection(ctx, project, loc)
	if err != nil {
		return Object{}, err
	}
	if !grant.ResultOnly || !httpsOrigin(grant.UploadOrigin) {
		return Object{}, NoReadRoute()
	}
	return c.putObject(ctx, grant, loc.Bucket, key, body)
}
