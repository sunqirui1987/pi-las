// 本文件用隔离 PostgreSQL 验证配置命令的身份、加密回读与幂等性。
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/cmd/internal/gateway"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestConfigurePlatform 使用测试账号和独立密钥目录，不向云端发起请求。
func TestConfigurePlatform(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.IsolatedURL(t)
	path := filepath.Join(t.TempDir(), "config.yaml")
	body, err := json.Marshal(map[string]string{"database_url": dsn})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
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
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	database := store.NewDatabase(db)
	accounts := account.NewAccountService(store.NewAccountRepository(database))
	user := account.CreateInput{
		Email:    "test@example.org",
		Name:     "测试管理员",
		Password: "test-admin-pass",
	}
	if err := accounts.Bootstrap(ctx, user); err != nil {
		t.Fatal(err)
	}
	input := []byte(`{
		"email":"test@example.org","password":"test-admin-pass",
		"MODEL":{"base_url":"https://model.example.org/v1","api_key":"example-model","default_model":"demo"},
		"LAS":{"las_default_api_key":"example-las"},
		"QINIU_RESULT":{"bucket":"test","prefix":"data/","s3_endpoint":"https://s3.cn-south-1.qiniucs.com","access_key":"test-ak","secret_key":"test-sk"}
	}`)
	wrong := bytes.ReplaceAll(input, []byte(user.Password), []byte("wrong"))
	if err := run(ctx, path, bytes.NewReader(wrong)); err == nil {
		t.Fatal("错误密码通过验证")
	}
	if _, err := os.Stat(path + ".state"); !os.IsNotExist(err) {
		t.Fatal("验证失败不应准备密钥")
	}
	for range 2 {
		if err := run(ctx, path, bytes.NewReader(input)); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := accounts.VerifyMember(ctx, user.Email, user.Password)
	if err != nil {
		t.Fatal(err)
	}
	ctx = auth.WithIdentity(ctx, account.WorkspaceIdentity(profile))
	service, err := gateway.OpenAdminConnections(ctx, path, database)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := service.ListGrants(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatal("重复执行未复用授权")
	}
	settings, err := service.GrantSettings(ctx, rows[0].ID)
	if err != nil || settings.SecretKey != "test-sk" {
		t.Fatal("结果连接回读失败")
	}
	current, err := service.ReadModel(ctx)
	if err != nil || current.APIKey != "example-model" {
		t.Fatal("模型配置回读失败")
	}
	lake, err := service.ReadLAS(ctx)
	if err != nil || lake.APIKey != "example-las" {
		t.Fatal("LAS 配置回读失败")
	}
	if err := run(ctx, path, strings.NewReader(strings.ReplaceAll(string(input), "data/", "other/"))); err == nil {
		t.Fatal("允许重复启用另一结果根")
	}
	if err := service.SetGrantDisabled(ctx, rows[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, path, bytes.NewReader(input)); err == nil {
		t.Fatal("允许覆盖停用授权")
	}
}
