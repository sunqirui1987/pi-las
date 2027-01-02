// 本文件通过真实 PostgreSQL 检查部署终端恢复边界和失败回滚。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestRecoveryInput 拒绝截断或混入额外字段的恢复请求。
func TestRecoveryInput(t *testing.T) {
	for _, input := range []string{"", "\n\nshort", "a\nb\nc\nd\n"} {
		err := run(t.Context(), "", strings.NewReader(input))
		if err == nil || !strings.Contains(err.Error(), "输入是否完整") {
			t.Fatal("未在读取配置前拦截无效输入")
		}
	}
}

// TestRecoveryFormLimit 确认表单超限有明确提示，不把截断的凭证传给数据库。
func TestRecoveryFormLimit(t *testing.T) {
	input := "\n\n" + strings.Repeat("a", 1024) + "\n"
	err := run(t.Context(), "", strings.NewReader(input))
	if err == nil || !strings.Contains(err.Error(), "输入内容过大") {
		t.Fatal("未提示恢复表单过大")
	}
}

// TestAdminRecovery 验证单管理员、多人歧义、角色限制、邮箱冲突与会话撤销。
func TestAdminRecovery(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.IsolatedURL(t)
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(fmt.Sprintf("database_url: %q\n", dsn)), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := model.InitDB(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := model.CloseDB(db); err != nil {
			t.Error(err)
		}
	}()
	const original = "original@example.test"
	const changed = "changed@example.test"
	const password = "original-demo-password"
	const replacement = "短"
	// recoverLogin 通过命令的标准输入协议提交，数据库连接与被测命令隔离。
	recoverLogin := func(from, to, secret string) error {
		return run(ctx, path, strings.NewReader(from+"\n"+to+"\n"+secret+"\n"))
	}
	if recoverLogin("", changed, replacement) == nil || db.Migrator().HasTable(&entity.User{}) {
		t.Fatal("恢复命令不得初始化空库")
	}
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	if recoverLogin("", changed, replacement) == nil {
		t.Fatal("恢复命令不得创建首位管理员")
	}
	repo := store.NewAccountRepository(store.NewDatabase(db))
	accounts := account.NewLoginService(repo, [32]byte{1})
	if err := accounts.Bootstrap(ctx, account.CreateInput{
		Email: original, Password: password, Name: "测试管理员",
	}); err != nil {
		t.Fatal(err)
	}
	first, token, err := accounts.Login(ctx, original, password)
	if err != nil {
		t.Fatal(err)
	}
	if err := recoverLogin("", "Changed@example.test", replacement); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.Current(ctx, token.Key); err == nil {
		t.Fatal("恢复后原会话仍然有效")
	}
	if _, _, err := accounts.Login(ctx, original, password); err == nil {
		t.Fatal("原邮箱密码仍可登录")
	}
	profile, token, err := accounts.Login(ctx, changed, replacement)
	if err != nil || profile.ID != first.ID || profile.Role != account.PlatformAdmin {
		t.Fatal("恢复后登录失败或管理员身份发生变化")
	}
	for _, user := range []entity.User{
		{ID: "member", Email: "member@example.test", Role: account.Member},
		{ID: "other", Email: "other@example.test", Role: account.PlatformAdmin},
		{ID: "disabled", Email: "disabled@example.test", Role: account.PlatformAdmin, Disabled: true},
	} {
		user.Name = "测试账号"
		user.PasswordHash = []byte("unused")
		if err := repo.InsertUser(ctx, &user); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []struct {
		from, to, secret string
	}{
		{"", original, password},
		{"member@example.test", "", password},
		{"disabled@example.test", "", password},
		{changed, "member@example.test", password},
		{changed, "invalid", password},
		{changed, "", "   "},
		{changed, "", "a\x00b"},
	} {
		if recoverLogin(input.from, input.to, input.secret) == nil {
			t.Fatal("错误目标、邮箱冲突或口令非法时不应成功")
		}
		if _, err := accounts.Current(ctx, token.Key); err != nil {
			t.Fatal("恢复失败误撤销会话")
		}
	}
	if err := recoverLogin(changed, "", password); err != nil {
		t.Fatal(err)
	}
	if _, _, err := accounts.Login(ctx, changed, password); err != nil {
		t.Fatal("指定管理员仅修改密码失败")
	}
}
