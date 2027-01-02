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
		"pilas_capture_files", "pilas_capture_parts", "pilas_captures",
		"pilas_client_tokens", "pilas_dataset_label_revisions", "pilas_dataset_version_sources", "pilas_dataset_versions", "pilas_datasets", "pilas_depth_previews", "pilas_kodo_connections",
		"pilas_las_connections", "pilas_model_connections", "pilas_operator_tasks", "pilas_operators", "pilas_receipts", "pilas_training_plans", "pilas_users",
		"pilas_work_node_versions", "pilas_work_nodes", "pilas_workflow_definitions", "pilas_workflow_node_results", "pilas_workflow_releases", "pilas_workflow_run_inputs", "pilas_workflow_run_steps", "pilas_workflow_runs",
	}
	want = append(want, "pilas_auth_keys", "pilas_dataset_batches", "pilas_dataset_partitions", "pilas_recordings", "pilas_conversion_tasks", "pilas_dataset_files")
	slices.Sort(want)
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
	if err := migrator.DropTable(&entity.WorkflowRunInput{}, &entity.DatasetVersionSource{}); err != nil {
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
	if err := migration.Apply(ctx, db); err == nil || migrator.HasTable(&entity.WorkflowRunInput{}) || migrator.HasTable(&entity.DatasetVersionSource{}) {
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

// TestRecordingUpgrade 重建单格式来源约束，检查旧登记保留、异常回滚与单表缺失拒绝。
func TestRecordingUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	row := entity.Dataset{
		WorkspaceID:  "workspace",
		ID:           "ds_keep",
		Source:       "KODO",
		Name:         "保留录制",
		Format:       "LEROBOT_V3",
		ConnectionID: "existing",
		Bucket:       "original",
		Prefix:       "raw/",
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal("创建测试登记失败")
	}
	m := db.Migrator()
	for _, name := range []string{"Recording", "pilas_recording_binding", "pilas_recording_format"} {
		if err := m.DropConstraint(&row, name); err != nil {
			t.Fatal("移除新增约束失败")
		}
	}
	row.CreatedAt = nil
	for _, column := range []string{"RecordingID", "Device", "RecordedAt", "DurationNS", "CreatedAt"} {
		if err := m.DropColumn(&row, column); err != nil {
			t.Fatal("移除录制引用失败")
		}
	}
	if err := m.DropTable(&entity.CaptureFile{}, &entity.CapturePart{}, &entity.Capture{}); err != nil {
		t.Fatal("恢复旧版结构失败")
	}
	// 测试夹具复现旧版具名约束，正式迁移只操作注册实体。
	if err := db.Exec(`ALTER TABLE pilas_datasets
 ADD CONSTRAINT pilas_dataset_binding_state CHECK (source IN ('KODO','UNBOUND') AND (source <> 'UNBOUND' OR (episodes IS NULL AND connection_id = '' AND bucket = '' AND prefix = ''))),
 ADD CONSTRAINT pilas_dataset_format CHECK (format = 'LEROBOT_V3'),
 ADD COLUMN unexpected boolean`).Error; err != nil {
		t.Fatal("恢复来源约束失败")
	}
	if migration.Apply(ctx, db) == nil || m.HasTable(&entity.Capture{}) || m.HasColumn(&row, "RecordingID") {
		t.Fatal("结构漂移时应回滚设备表和引用列")
	}
	if err := m.DropColumn(&row, "unexpected"); err != nil {
		t.Fatal("移除漂移列失败")
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var saved entity.Dataset
	if err := db.Where("workspace_id = ? AND id = ?", row.WorkspaceID, row.ID).Take(&saved).Error; err != nil || saved != row {
		t.Fatal("旧录制登记丢失或被改变")
	}
	if err := m.DropTable(&entity.CapturePart{}); err != nil {
		t.Fatal("移除分片表失败")
	}
	if migration.Apply(ctx, db) == nil || m.HasTable(&entity.CapturePart{}) {
		t.Fatal("单独缺少分片表不能自动重建")
	}
}

// TestReceiverUpgrade 模拟已接入设备的工作台，校验缺列组合与原始授权保留。
func TestReceiverUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	user := entity.User{ID: "sender", Email: "sender@example.test", Role: "user", PasswordHash: []byte("fixture")}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	row := entity.Capture{
		WorkspaceID: "workspace",
		ID:          "rec_keep",
		Owner:       user.ID,
		Name:        "已有设备",
		State:       "WAITING",
		ExpiresAt:   time.Now().Add(time.Hour),
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	m := db.Migrator()
	for _, name := range []string{"Device", "StartedAt", "DurationNS", "Plan", "Failure", "LeaseUntil"} {
		if err := m.DropColumn(&row, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Device", "RecordedAt"} {
		if err := m.DropColumn(&entity.Dataset{}, name); err != nil {
			t.Fatal(err)
		}
	}
	if migration.Apply(ctx, db) == nil || m.HasColumn(&row, "Plan") {
		t.Fatal("部分升级时不应创建订阅字段")
	}
	if err := m.DropColumn(&entity.Dataset{}, "DurationNS"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var saved entity.Capture
	if err := db.Where("workspace_id = ? AND id = ?", row.WorkspaceID, row.ID).Take(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.State != "WAITING" || saved.Device != "" || saved.StartedAt != nil || saved.Plan != nil {
		t.Fatal("授权或未知来源被覆盖")
	}
}

// TestCloudFileIndexes 复现空文件表，验证来源异常时整组回滚，并检查成功后只剩对象引用。
func TestCloudFileIndexes(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	models := []any{&entity.CapturePart{}, &entity.CaptureFile{}, &entity.DatasetFile{}}
	m := db.Migrator()
	for _, model := range models {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			t.Fatal(err)
		}
		for name, check := range stmt.Schema.ParseCheckConstraints() {
			if check.Field != nil && (check.Field.Name == "Size" || check.Field.Name == "Digest") {
				if err := m.DropConstraint(model, name); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, column := range []string{"ConnectionID", "Bucket", "Prefix", "ObjectKey"} {
			if err := m.DropColumn(model, column); err != nil {
				t.Fatal(err)
			}
		}
	}
	// 测试专用 DDL 复现已移除的正文列和旧约束，最后一个约束故意延迟添加。
	for _, ddl := range []string{
		"ALTER TABLE pilas_capture_parts DROP COLUMN size, ADD COLUMN payload bytea NOT NULL",
		"ALTER TABLE pilas_capture_files ADD COLUMN body bytea NOT NULL, ADD CONSTRAINT pilas_capture_file_size CHECK(size > 0 AND size = octet_length(body))",
		"ALTER TABLE pilas_dataset_files ADD COLUMN body bytea NOT NULL",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	if migration.Apply(ctx, db) == nil || !m.HasColumn(&entity.CapturePart{}, "payload") || m.HasColumn(&entity.CaptureFile{}, "object_key") {
		t.Fatal("来源结构不完整时必须整组回滚")
	}
	if err := db.Exec("ALTER TABLE pilas_dataset_files ADD CONSTRAINT pilas_file_size CHECK(size > 0 AND size = octet_length(body))").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	for _, model := range models {
		if m.HasColumn(model, "body") || m.HasColumn(model, "payload") || !m.HasColumn(model, "object_key") {
			t.Fatal("文件表必须只保存云端引用")
		}
	}
}

// TestLabelRevisionUpgrade 验证已有登记和当前引用在增量迁移及重复执行后保持原值。
func TestLabelRevisionUpgrade(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropTable(&entity.DatasetLabelRevision{}); err != nil {
		t.Fatal(err)
	}
	count := 1
	row := entity.Dataset{WorkspaceID: "local", ID: "existing", Name: "现有录制", Source: "KODO", Format: entity.DatasetFormat, Episodes: &count}
	if err := db.WithContext(ctx).Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	before := entity.DatasetVersion{WorkspaceID: row.WorkspaceID, DatasetID: row.ID, Snapshot: []byte(`{"reference": "original"}`)}
	if err := db.WithContext(ctx).Create(&before).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
		var current entity.DatasetVersion
		err := db.WithContext(ctx).Where("workspace_id = ? AND dataset_id = ?", row.WorkspaceID, row.ID).Take(&current).Error
		if err != nil || string(current.Snapshot) != string(before.Snapshot) {
			t.Fatal("升级修改了已有结果引用")
		}
		assertRowCount(t, db, &entity.DatasetLabelRevision{}, 0)
	}
}

// 已有工作台升级时只增加深度索引，旧标注按需补存视频。
func TestDepthPreviewUpgrade(t *testing.T) {
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropTable(&entity.DepthPreview{}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migration.Apply(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		assertRowCount(t, db, &entity.DepthPreview{}, 0)
	}
}
