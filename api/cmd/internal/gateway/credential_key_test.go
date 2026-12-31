// 本文件验证网关首启、重启和异常状态下的凭证加密材料。
package gateway

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// keyTestConfig 创建仅定位状态目录的临时配置，不使用实际部署配置。
func keyTestConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestCredentialKeyConcurrent 验证并发首启只安装一把 Kodo 密钥，且与模型连接的密钥独立。
func TestCredentialKeyConcurrent(t *testing.T) {
	configPath := keyTestConfig(t)
	type result struct {
		key []byte
		err error
	}
	const readers = 12
	results := make(chan result, readers)
	start := make(chan struct{})
	for range readers {
		go func() {
			<-start
			key, err := credentialKey(configPath, kodoKeyFile)
			results <- result{key: key, err: err}
		}()
	}
	close(start)
	var first []byte
	for range readers {
		current := <-results
		if current.err != nil || len(current.key) != credentialKeyBytes {
			t.Errorf("读取完整密钥失败: %v", current.err)
			continue
		}
		if first == nil {
			first = current.key
		}
		if !bytes.Equal(first, current.key) {
			t.Error("并发启动读取到不同密钥")
		}
	}
	modelKey, err := credentialKey(configPath, modelConnectionKeyFile)
	if err != nil || bytes.Equal(first, modelKey) {
		t.Fatalf("模型连接未获得独立密钥: %v", err)
	}
}

// TestCredentialKeyRefusesUnsafeFile 确认损坏或权限不合规时不会替换已有文件。
func TestCredentialKeyRefusesUnsafeFile(t *testing.T) {
	cases := []struct {
		name string
		mode os.FileMode
		size int
	}{
		{name: "内容不完整", mode: 0600, size: 1},
		{name: "权限过宽", mode: 0644, size: credentialKeyBytes},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			configPath := keyTestConfig(t)
			state := configPath + ".state"
			if err := os.Mkdir(state, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(state, kodoKeyFile)
			original := bytes.Repeat([]byte{1}, test.size)
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, test.mode); err != nil {
				t.Fatal(err)
			}
			if _, err := credentialKey(configPath, kodoKeyFile); err == nil {
				t.Fatal("不安全的密钥被接受")
			}
			stored, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(original, stored) {
				t.Fatal("原密钥材料不应被替换")
			}
		})
	}
}

// TestKodoCredentialsAfterRestart 在独立 PostgreSQL schema 验证重建仓储可解密原连接。
func TestKodoCredentialsAfterRestart(t *testing.T) {
	db := testdb.Open(t)
	ctx := auth.WithIdentity(t.Context(), auth.Identity{
		Subject: "test-member", WorkspaceID: domain.WorkspaceID, Kind: auth.ConsoleSession,
	})
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	configPath := keyTestConfig(t)
	key, err := credentialKey(configPath, kodoKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := store.NewKodoRepository(store.NewDatabase(db), key)
	if err != nil {
		t.Fatal(err)
	}
	grant := kodo.Connection{
		WorkspaceID: domain.WorkspaceID,
		Location:    storage.Location{ConnectionID: "kodo_restart", Bucket: "samples", Prefix: "input/"},
		Purpose:     storage.Recording,
		ListOrigin:  "https://list.example.test", StatOrigin: "https://stat.example.test",
		DownloadDomain: "https://download.example.test",
		AccessKey:      "fixture-access-key", SecretKey: "fixture-secret-key",
	}
	if err := repository.Save(ctx, grant, true); err != nil {
		t.Fatal(err)
	}
	reloadedKey, err := credentialKey(configPath, kodoKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := store.NewKodoRepository(store.NewDatabase(db), reloadedKey)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := reopened.ReadConnection(ctx, grant.WorkspaceID, grant.Location)
	if err != nil || connection.AccessKey != grant.AccessKey || connection.SecretKey != grant.SecretKey {
		t.Fatalf("重新读取凭证失败: %v", err)
	}
}

// TestMissingCredentialAfterStartup 验证已对外提供服务的实例不能自动补发丢失的密钥。
func TestMissingCredentialAfterStartup(t *testing.T) {
	path := keyTestConfig(t)
	for _, name := range []string{kodoKeyFile, modelConnectionKeyFile, lasConnectionKeyFile, clientKeyFile} {
		if _, err := credentialKey(path, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := sealCredentialKeys(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(path+".state", clientKeyFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := credentialKey(path, clientKeyFile); err == nil {
		t.Fatal("不应替换已在使用的工作台凭证密钥")
	}
	if err := os.Remove(filepath.Join(path+".state", kodoKeyFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := credentialKey(path, kodoKeyFile); err == nil {
		t.Fatal("已在使用的密钥丢失后不应生成新密钥")
	}
}

// TestReadKodoKey 确保导入命令无法初始化私有目录，只能读取网关已安装的密钥。
func TestReadKodoKey(t *testing.T) {
	path := keyTestConfig(t)
	if _, err := ReadKodoKey(path); err == nil {
		t.Fatal("不应创建缺失的存储密钥")
	}
	if _, err := os.Stat(path + ".state"); !os.IsNotExist(err) {
		t.Fatal("只读命令创建了私有目录")
	}
	installed, err := credentialKey(path, kodoKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	current, err := ReadKodoKey(path)
	if err != nil || !bytes.Equal(current, installed) {
		t.Fatal("未复用网关的存储密钥")
	}
}
