// 本文件验证当前结构重复初始化和结构不匹配时的只读行为。
package migration_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestCurrentSchemaPreservesSettings 验证重复初始化不会改写存储连接。
func TestCurrentSchemaPreservesSettings(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	connection := entity.KodoConnection{
		ID: "result", WorkspaceID: domain.WorkspaceID, Bucket: "samples", Prefix: "result/",
		S3Endpoint: "https://s3.cn-south-1.qiniucs.com", DownloadDomain: "https://download.example.test",
		Credentials: []byte("fixture ciphertext"), Disabled: true,
	}
	if err := db.Create(&connection).Error; err != nil {
		t.Fatal("无法建立存储夹具")
	}
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	var saved entity.KodoConnection
	if err := db.Where("workspace_id = ? AND id = ?", connection.WorkspaceID, connection.ID).Take(&saved).Error; err != nil {
		t.Fatal("重复初始化后找不到连接")
	}
	if !reflect.DeepEqual(saved, connection) {
		t.Fatal("重复初始化改变了存储配置")
	}
}

// TestRejectsPartialSchema 验证启动检查和显式初始化均不会转换或补齐非空的旧结构。
func TestRejectsPartialSchema(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := db.Exec("CREATE TABLE pilas_workflows (project text NOT NULL, id text PRIMARY KEY)").Error; err != nil {
		t.Fatal("无法建立不匹配结构夹具")
	}
	if err := db.Table("pilas_workflows").Create(map[string]any{"project": "other-scope", "id": "example"}).Error; err != nil {
		t.Fatal("无法保存不匹配结构夹具数据")
	}
	for _, err := range []error{migration.Check(ctx, db), migration.Apply(ctx, db)} {
		if err == nil || !strings.Contains(err.Error(), "空 PostgreSQL schema") {
			t.Fatalf("非空且不匹配的结构应提示使用空 schema：%v", err)
		}
	}
	if db.Migrator().HasTable(&entity.User{}) || db.Migrator().HasColumn("pilas_workflows", "workspace_id") {
		t.Fatal("不匹配结构不得被初始化或补齐")
	}
	var scope string
	if err := db.Table("pilas_workflows").Where("id = ?", "example").Pluck("project", &scope).Error; err != nil || scope != "other-scope" {
		t.Fatal("拒绝初始化后原记录必须保持不变")
	}
}

// TestRejectsMissingOperatorRegistry 验证即使只缺目录表也拒绝补表或重新登记。
func TestRejectsMissingOperatorRegistry(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	// 不使用 GORM DropTable 的 CASCADE，确保夹具只缺目录表。
	if err := db.Exec("DROP TABLE pilas_operators").Error; err != nil {
		t.Fatal("无法建立缺少目录表的夹具")
	}
	for _, err := range []error{migration.Check(ctx, db), migration.Apply(ctx, db)} {
		if err == nil || !strings.Contains(err.Error(), "缺少表 pilas_operators") {
			t.Fatalf("缺少目录表应使结构检查失败：%v", err)
		}
	}
	if db.Migrator().HasTable(&entity.OperatorRegistration{}) {
		t.Fatal("初始化命令不得补建缺少的目录表")
	}
}

// TestRejectsSchemaDrift 验证启动和初始化都拒绝当前表上与实体不符的多余约束。
func TestRejectsSchemaDrift(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE pilas_operator_verifications ADD CONSTRAINT unexpected_check CHECK (true)").Error; err != nil {
		t.Fatal("无法建立多余约束夹具")
	}
	for _, err := range []error{migration.Check(ctx, db), migration.Apply(ctx, db)} {
		if err == nil || !strings.Contains(err.Error(), "存在未声明约束 pilas_operator_verifications") {
			t.Fatalf("多余约束应使结构检查失败：%v", err)
		}
	}
	if !db.Migrator().HasConstraint(&entity.OperatorVerification{}, "unexpected_check") {
		t.Fatal("不匹配的约束不得自动删除")
	}
}
