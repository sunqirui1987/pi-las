// 本文件验证终端选择的边界，以及临时导入身份与网页会话的隔离。
package main

import (
	"bufio"
	"bytes"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestChooseRoot 验证仅唯一来源可自动选择，拒绝无授权、空输入和越界编号。
func TestChooseRoot(t *testing.T) {
	roots := []storage.Location{
		{ConnectionID: "first", Bucket: "lab", Prefix: "raw/"},
		{ConnectionID: "second", Bucket: "lab", Prefix: "other/"},
	}
	var output bytes.Buffer
	if _, err := chooseRoot(nil, nil, &output); err == nil {
		t.Fatal("没有录制来源时应拒绝上传")
	}
	root, err := chooseRoot(roots[:1], nil, &output)
	if err != nil || root != roots[0] || output.Len() != 0 {
		t.Fatal("唯一来源应自动选用")
	}
	for _, line := range []string{"", "\n", "0\n", "3\n", "1", "lab\n"} {
		if _, err := chooseRoot(roots, bufio.NewReader(strings.NewReader(line)), &output); err == nil {
			t.Fatal("不能在选择无效时静默选用第一个来源")
		}
	}
	root, err = chooseRoot(roots, bufio.NewReader(strings.NewReader("2\n")), &output)
	if err != nil || root != roots[1] || !strings.Contains(output.String(), "lab/other/") {
		t.Fatal("多来源应使用明确选择的目录")
	}
}

// TestVerifyMemberSession 用真实数据库确认导入校验不轮换或撤销已登录的会话。
func TestVerifyMemberSession(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	accounts := account.NewAccountService(store.NewAccountRepository(store.NewDatabase(db)))
	input := account.CreateInput{Name: "导入测试", Email: "member@example.test", Password: "login-fixture-password"}
	if err := accounts.Bootstrap(ctx, input); err != nil {
		t.Fatal(err)
	}
	profile, token, err := accounts.Login(ctx, input.Email, input.Password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.VerifyMember(ctx, input.Email, "invalid"); err == nil {
		t.Fatal("错误密码通过了校验")
	}
	verified, err := accounts.VerifyMember(ctx, input.Email, input.Password)
	if err != nil || verified.ID != profile.ID {
		t.Fatal("未获得原成员身份")
	}
	current, err := accounts.Current(ctx, token)
	if err != nil || current.ID != profile.ID {
		t.Fatal("网页会话被修改")
	}
}
