// Package testdb 为 PostgreSQL 测试提供独立结构，不开放生产连接入口。
package testdb

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Open 只接受显式测试库，并为每个用例创建随机命名的独立 schema。
func Open(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("PILAS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("设置 PILAS_TEST_DATABASE_URL 运行 PostgreSQL 集成测试")
	}
	address, err := url.Parse(dsn)
	if err != nil || (address.Scheme != "postgres" && address.Scheme != "postgresql") {
		t.Fatal("测试库必须使用 PostgreSQL URL")
	}
	admin, err := model.InitDB(t.Context(), address.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := model.CloseDB(admin); err != nil {
			t.Error(err)
		}
	})
	name := domain.ID("pilas_test_")
	schema := clause.Table{Name: name}
	if err := admin.WithContext(t.Context()).Exec("CREATE SCHEMA ?", schema).Error; err != nil {
		t.Fatal("创建隔离 schema 失败")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := admin.WithContext(ctx).Exec("DROP SCHEMA ? CASCADE", schema).Error; err != nil {
			t.Error("清理测试专用 schema 失败")
		}
	})
	query := address.Query()
	query.Set("search_path", name)
	address.RawQuery = query.Encode()
	db, err := model.InitDB(t.Context(), address.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := model.CloseDB(db); err != nil {
			t.Error(err)
		}
	})
	return db
}
