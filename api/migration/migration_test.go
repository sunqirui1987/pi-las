// 结构迁移测试在隔离的 PostgreSQL schema 验证表、数据与事务边界。
package migration_test

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestMigrationConcurrency 验证检查不建表，并发初始化只创建当前结构。
func TestMigrationConcurrency(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Check(ctx, db); err == nil || db.Migrator().HasTable(&entity.User{}) {
		t.Fatal("空结构检查应失败且不得建表")
	}
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			if err := migration.Apply(ctx, db); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if err := migration.Check(ctx, db); err != nil {
		t.Fatal(err)
	}
	tables, err := db.Migrator().GetTables()
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(tables)
	want := []string{
		"pilas_client_tokens", "pilas_datasets", "pilas_execution_events", "pilas_execution_runs", "pilas_execution_steps", "pilas_invitations",
		"pilas_kodo_connections", "pilas_model_connections", "pilas_operator_verifications",
		"pilas_receipts", "pilas_snapshots", "pilas_users",
		"pilas_versions", "pilas_workflows",
	}
	if !slices.Equal(tables, want) {
		t.Fatalf("空库只应创建当前工作台表，实际：%v", tables)
	}
}

// TestMigrationPreservesExisting 验证工作台初始化不修改无关业务表。
func TestMigrationPreservesExisting(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := db.Exec("CREATE TABLE external_records (name text NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("external_records").Create(map[string]any{"name": "外部记录"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := db.Table("external_records").Pluck("name", &name).Error; err != nil || name != "外部记录" {
		t.Fatal("无关表的数据必须保留")
	}
	if err := migration.Check(ctx, db); err != nil {
		t.Fatal(err)
	}
}

// TestMigrationRollback 用同名视图阻断靠后的建表，验证先前的 DDL 一并回滚。
func TestMigrationRollback(t *testing.T) {
	db := testdb.Open(t)
	if err := db.Exec("CREATE VIEW pilas_receipts AS SELECT 1 AS conflict").Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(t.Context(), db); err == nil {
		t.Fatal("结构冲突应使迁移失败")
	}
	for _, row := range []any{&entity.User{}, &entity.Workflow{}, &entity.ExecutionStep{}} {
		if db.Migrator().HasTable(row) {
			t.Fatalf("失败迁移留下了 %T", row)
		}
	}
	var existing int
	if err := db.Table("pilas_receipts").Pluck("conflict", &existing).Error; err != nil || existing != 1 {
		t.Fatal("已有视图必须保留")
	}
}

// TestMigrationConstraints 验证 ORM 标签实际生成复合外键、检查约束、表达式索引和 JSONB 列。
func TestMigrationConstraints(t *testing.T) {
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, relation := range []struct {
		row  any
		name string
	}{
		{&entity.WorkflowVersion{}, "pilas_version_workflow_fk"},
		{&entity.Snapshot{}, "pilas_snapshot_dataset_fk"},
		{&entity.ExecutionRun{}, "pilas_execution_version_fk"},
		{&entity.ExecutionRun{}, "pilas_execution_target_fk"},
		{&entity.ExecutionRun{}, "pilas_execution_snapshot_fk"},
		{&entity.ExecutionStep{}, "pilas_execution_step_fk"},
		{&entity.ExecutionEvent{}, "pilas_execution_event_fk"},
	} {
		if !db.Migrator().HasConstraint(relation.row, relation.name) {
			t.Errorf("缺少外键 %s", relation.name)
		}
	}
	for _, name := range []string{"pilas_execution_schedule", "pilas_execution_history"} {
		if !db.Migrator().HasIndex(&entity.ExecutionRun{}, name) {
			t.Errorf("缺少索引 %s", name)
		}
	}
	graph := json.RawMessage(`{"nodes":[],"edges":[]}`)
	row := entity.Workflow{WorkspaceID: "alpha", ID: "workflow", Name: "样本处理", Revision: 1, Graph: graph}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal("写入 JSONB 草稿失败")
	}
	var read entity.Workflow
	if err := db.Where("workspace_id = ? AND id = ?", row.WorkspaceID, row.ID).Take(&read).Error; err != nil || !json.Valid(read.Graph) {
		t.Fatal("JSONB 草稿往返失败")
	}
	version := entity.WorkflowVersion{WorkspaceID: "beta", WorkflowID: row.ID, Version: 1, Graph: graph}
	requireSQLState(t, db.Create(&version).Error, "23503")
	version.WorkspaceID = row.WorkspaceID
	version.Version = 0
	requireSQLState(t, db.Create(&version).Error, "23514")
	dataset := entity.Dataset{WorkspaceID: "alpha", ID: "one", Name: "Clips", Format: "LEROBOT_V3", Source: "UNBOUND"}
	if err := db.Create(&dataset).Error; err != nil {
		t.Fatal("创建数据集失败")
	}
	dataset.ID = "two"
	dataset.Name = "clips"
	requireSQLState(t, db.Create(&dataset).Error, "23505")
	dataset.WorkspaceID = "beta"
	if err := db.Create(&dataset).Error; err != nil {
		t.Fatal("命名约束必须按工作空间隔离")
	}
}

// requireSQLState 按数据库返回的约束类别核对失败原因，不输出原始行数据。
func requireSQLState(t *testing.T, err error, expected string) {
	t.Helper()
	// state 只匹配约束断言所需的错误分类。
	var state interface {
		// SQLState 返回用于断言约束类别的 PostgreSQL 分类码。
		SQLState() string
	}
	if !errors.As(err, &state) || state.SQLState() != expected {
		t.Fatalf("未得到预期的 PostgreSQL SQLSTATE %s", expected)
	}
}
