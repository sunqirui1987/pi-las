// 本文件用隔离目录和显式模拟的对象存储验证上传预检、权限及恢复。
package dataset

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// sampleFixture 按写入次序模拟成员停用和存储回执丢失。
type sampleFixture struct {
	actor       auth.Identity
	root        storage.Location
	saved       []storage.Object
	checks      int
	writes      int
	loseReceipt bool
	disabled    bool
}

// ResolveWorkspace 确认每次新写入前均复核原工作台和操作人。
func (f *sampleFixture) ResolveWorkspace(_ context.Context, subject, workspace string) (auth.Identity, error) {
	f.checks++
	if f.disabled || subject != f.actor.Subject || workspace != f.actor.WorkspaceID {
		return auth.Identity{}, errors.New("成员不可用")
	}
	return f.actor, nil
}

// AuthorizeRead 只允许检查已选择的录制来源下的测试目录。
func (f *sampleFixture) AuthorizeRead(_ context.Context, workspace string, folder storage.Location) error {
	expected := f.root
	expected.Prefix += "test_data/"
	if workspace != f.actor.WorkspaceID || folder != expected {
		return storage.NoReadRoute()
	}
	return nil
}

// List 在第二页才返回已有对象，防止只核对首页便开始写入。
func (f *sampleFixture) List(_ context.Context, _ string, _ storage.Location, marker string) ([]storage.Object, string, error) {
	if marker == "" {
		return nil, "next", nil
	}
	return f.saved, "", nil
}

// UploadSample 先保存对象再模拟丢失回执，检查是否发生自动补发。
func (f *sampleFixture) UploadSample(_ context.Context, workspace string, root storage.Location, object storage.Object, body []byte) error {
	f.writes++
	if workspace != f.actor.WorkspaceID || root != f.root || string(body) != "demo" || f.checks < f.writes {
		return errors.New("上传范围、正文或复核次数错误")
	}
	f.saved = append(f.saved, object)
	if f.loseReceipt {
		return errors.New("回执丢失")
	}
	return nil
}

// TestSampleRecovery 确认写入未知时中止，重跑按远端指纹补齐，禁止覆盖冲突对象。
func TestSampleRecovery(t *testing.T) {
	fixture := &sampleFixture{
		actor:       auth.Identity{Subject: "member", WorkspaceID: domain.WorkspaceID, Kind: auth.ConsoleSession},
		root:        storage.Location{ConnectionID: "source", Bucket: "lab", Prefix: "raw/"},
		loseReceipt: true,
	}
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := dir.Mkdir("clips", 0700); err != nil {
		t.Fatal(err)
	}
	var files []releaseFile
	for _, name := range []string{"clips/a.json", "clips/b.json"} {
		if err := dir.WriteFile(name, []byte("demo"), 0600); err != nil {
			t.Fatal(err)
		}
		files = append(files, releaseFile{
			Path:   name,
			Size:   4,
			ETag:   "known",
			SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("demo"))),
		})
	}
	service := NewPublicRecordingService(fixture, fixture)
	ctx := auth.WithIdentity(t.Context(), fixture.actor)
	// upload 只替换固定发布清单，保留本地校验和所有远端状态检查。
	upload := func() error {
		return service.uploadFiles(ctx, fixture.actor, fixture.root, dir.FS(), files)
	}
	if err := upload(); err == nil || fixture.writes != 1 || fixture.saved[0].Key != "raw/test_data/clips/a.json" {
		t.Fatal("回执丢失后不应继续上传或重发")
	}
	fixture.loseReceipt = false
	fixture.disabled = true
	if err := upload(); err == nil || fixture.writes != 1 {
		t.Fatal("已停用成员仍能写入")
	}
	fixture.disabled = false
	if err := upload(); err != nil || fixture.writes != 2 || fixture.saved[1].Key != "raw/test_data/clips/b.json" {
		t.Fatal("未正确跳过已确认的对象")
	}
	if err := upload(); err != nil || fixture.writes != 2 {
		t.Fatal("再次执行不应产生新写入")
	}
	fixture.saved = fixture.saved[1:]
	fixture.saved[0].Hash = "different"
	var problem *domain.Error
	if err := upload(); !errors.As(err, &problem) || problem.Code != "CONFLICT" || fixture.writes != 2 {
		t.Fatal("第二页存在同名冲突时应在写入前中止")
	}
	fixture.saved = nil
	if err := dir.WriteFile(files[1].Path, []byte("edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := upload(); err == nil || fixture.writes != 2 {
		t.Fatal("本地后续文件被修改时也不能提交首个对象")
	}
}

// TestSampleInput 拒绝客户令牌、伪造清单和指向同内容的符号链接。
func TestSampleInput(t *testing.T) {
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := dir.WriteFile("manifest.json", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	service := NewPublicRecordingService(nil, nil)
	root := storage.Location{ConnectionID: "source", Bucket: "lab", Prefix: "raw/"}
	for kind, code := range map[auth.Kind]string{auth.APIKey: "FORBIDDEN", auth.ConsoleSession: "INVALID_INPUT"} {
		actor := auth.Identity{Kind: kind, Subject: "actor", WorkspaceID: domain.WorkspaceID}
		var problem *domain.Error
		err := service.Upload(auth.WithIdentity(t.Context(), actor), root, dir.FS())
		if !errors.As(err, &problem) || problem.Code != code {
			t.Fatal("未按身份和清单顺序拒绝输入")
		}
	}
	if err := dir.Symlink("manifest.json", "other.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := readRecordingFile(dir.FS(), "other.json", 2, fmt.Sprintf("%x", sha256.Sum256([]byte("{}")))); err == nil {
		t.Fatal("禁止上传符号链接")
	}
}

// ReadSmall 上传恢复测试不得读取未选择的回放内容。
func (f *sampleFixture) ReadSmall(context.Context, string, storage.Location, storage.Object, int64) ([]byte, error) {
	return nil, errors.New("不应下载样例")
}
