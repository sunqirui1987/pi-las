// 结构迁移测试在临时 PostgreSQL schema 验证表、数据与事务边界。
package migration_test

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
	"gorm.io/gorm"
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
		"pilas_client_tokens", "pilas_dataset_result_sources", "pilas_dataset_results", "pilas_datasets", "pilas_kodo_connections",
		"pilas_las_connections", "pilas_model_connections", "pilas_operator_tasks", "pilas_operators", "pilas_receipts", "pilas_users",
		"pilas_work_node_versions", "pilas_work_nodes", "pilas_workflow_definitions", "pilas_workflow_node_results", "pilas_workflow_releases", "pilas_workflow_run_inputs", "pilas_workflow_run_steps", "pilas_workflow_runs",
	}
	if !slices.Equal(tables, want) {
		t.Fatalf("空库只应创建当前工作台表，实际：%v", tables)
	}
	assertRowCount(t, db, &entity.OperatorRegistration{}, 6)
}

// assertRowCount 验证初始化后表中的记录数，不输出业务数据。
func assertRowCount(t *testing.T, db *gorm.DB, model any, want int64) {
	t.Helper()
	var got int64
	if err := db.Model(model).Count(&got).Error; err != nil || got != want {
		t.Fatalf("%T 记录数为 %d，期望 %d；查询失败：%t", model, got, want, err != nil)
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
	for _, row := range []any{&entity.User{}, &entity.Dataset{}, &entity.OperatorTask{}} {
		if db.Migrator().HasTable(row) {
			t.Fatalf("失败迁移留下了 %T", row)
		}
	}
	var existing int
	if err := db.Table("pilas_receipts").Pluck("conflict", &existing).Error; err != nil || existing != 1 {
		t.Fatal("已有视图必须保留")
	}
}

// TestMigrationConstraints 验证 ORM 标签实际生成状态检查约束、领取索引和范围内的名称约束。
func TestMigrationConstraints(t *testing.T) {
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasIndex(&entity.OperatorTask{}, "pilas_operator_task_claim") {
		t.Fatal("缺少任务领取索引")
	}
	task := entity.OperatorTask{
		WorkspaceID: "alpha",
		ID:          "task_invalid",
		Status:      "UNKNOWN",
		Input:       []byte("null"),
	}
	requireSQLState(t, db.Create(&task).Error, "23514")
	dataset := entity.Dataset{
		WorkspaceID: "alpha",
		ID:          "one",
		Name:        "Clips",
		Format:      "LEROBOT_V3",
		Source:      "UNBOUND",
	}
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

// TestWorkflowSourcesUpgrade 从两张来源表均未引入的结构升级，拒绝用空表掩盖单表丢失。
func TestWorkflowSourcesUpgrade(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	migrator := db.WithContext(ctx).Migrator()
	if err := migrator.DropTable(&entity.WorkflowRunInput{}, &entity.DatasetResultSource{}); err != nil {
		t.Fatal(err)
	}
	if err := migration.Check(ctx, db); err == nil {
		t.Fatal("只读检查不应补建来源表")
	}
	// 旧快照缺少多路依赖。升级必须等旧执行器写入终态，拒绝时两张新表都不能留下。
	definition := entity.WorkflowDefinition{
		WorkspaceID: "fixture",
		ID:          "flow",
		Revision:    1,
		Latest:      1,
		Graph:       []byte("{}"),
	}
	release := entity.WorkflowRelease{
		WorkspaceID: "fixture",
		WorkflowID:  "flow",
		Version:     1,
		Graph:       []byte("{}"),
	}
	run := entity.WorkflowRun{
		WorkspaceID:    "fixture",
		WorkflowID:     "flow",
		ID:             "run",
		ReleaseVersion: 1,
		Revision:       1,
		Mode:           "all",
		Status:         "PENDING",
		Snapshot:       []byte("{}"),
	}
	for _, row := range []any{&definition, &release, &run} {
		if err := db.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := migration.Apply(ctx, db); err == nil || migrator.HasTable(&entity.WorkflowRunInput{}) || migrator.HasTable(&entity.DatasetResultSource{}) {
		t.Fatal("不得在旧工作流仍在执行时升级")
	}
	changed := db.WithContext(ctx).Model(&entity.WorkflowRun{}).
		Where("workspace_id = ? AND id = ? AND status = ?", run.WorkspaceID, run.ID, "PENDING").
		Updates(map[string]any{"status": "COMPLETED", "ended_at": time.Now().UTC()})
	if changed.Error != nil || changed.RowsAffected != 1 {
		t.Fatalf("模拟原运行收束失败 %v", changed.Error)
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	assertRowCount(t, db, &entity.OperatorRegistration{}, 6)
	assertRowCount(t, db, &entity.WorkflowRun{}, 1)
	if err := migrator.DropTable(&entity.WorkflowRunInput{}); err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(ctx, db); err == nil || migrator.HasTable(&entity.WorkflowRunInput{}) {
		t.Fatal("部分缺表必须拒绝自动补建")
	}
}
