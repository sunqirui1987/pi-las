// 本文件在独立 PostgreSQL schema 验证已发布结构升级和归档事务。
package migration_test

import (
	"bytes"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
	"gorm.io/gorm"
)

const (
	sourceTable  = "pilas_operator_verifications"
	archiveTable = "archive_pilas_operator_verifications"
)

// verificationFixture 仅用于重现上一版已发布的算子验证表及其记录。
type verificationFixture struct {
	WorkspaceID        string `gorm:"column:workspace_id;type:text;primaryKey"`
	OperatorID         string `gorm:"column:operator_id;type:text;primaryKey"`
	ConnectionRevision string `gorm:"column:connection_revision;type:text;not null"`
	ConfigRevision     string `gorm:"column:config_revision;type:text;not null"`
}

// TableName 返回上一版的算子验证表名。
func (verificationFixture) TableName() string {
	return sourceTable
}

// verificationWorkspace 构造同时包含当前表和待归档表的工作台。
func verificationWorkspace(t *testing.T) (*gorm.DB, verificationFixture) {
	t.Helper()
	db := testdb.Open(t).WithContext(t.Context())
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	row := verificationFixture{
		WorkspaceID:        domain.WorkspaceID,
		OperatorID:         "example",
		ConnectionRevision: "private-connection-revision",
		ConfigRevision:     "private-config-revision",
	}
	if err := db.Migrator().CreateTable(&row); err != nil {
		t.Fatal("创建旧表失败")
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal("写入原始验证记录失败")
	}
	return db, row
}

// requireVerification 核对归档前后的完整记录，不输出修订内容。
func requireVerification(t *testing.T, db *gorm.DB, table string, want verificationFixture) {
	t.Helper()
	var got verificationFixture
	err := db.Table(table).Where("workspace_id = ? AND operator_id = ?", want.WorkspaceID, want.OperatorID).Take(&got).Error
	if err != nil || got != want {
		t.Fatal("验证记录丢失或发生变化")
	}
}

// TestArchivePreservesWorkspace 验证网关只读放行额外表，显式迁移只归档已知旧表。
func TestArchivePreservesWorkspace(t *testing.T) {
	db, row := verificationWorkspace(t)
	las := entity.LASConnection{
		WorkspaceID: domain.WorkspaceID,
		Credentials: []byte("fixture-ciphertext"),
		Revision:    "base",
		SealID:      "combined",
	}
	if err := db.Create(&las).Error; err != nil {
		t.Fatal("创建 LAS 连接夹具失败")
	}
	if err := db.Exec("CREATE TABLE pilas_private_notes AS SELECT 42 AS marker").Error; err != nil {
		t.Fatal("创建未知表失败")
	}
	if err := migration.Check(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	requireVerification(t, db, sourceTable, row)
	if db.Migrator().HasTable(archiveTable) {
		t.Fatal("只读检查不得归档")
	}
	var output bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&output).With("migration_id", "mig_fixture"))
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	if db.Migrator().HasTable(sourceTable) {
		t.Fatal("显式迁移后仍存在原表")
	}
	requireVerification(t, db, archiveTable, row)
	var saved entity.LASConnection
	if err := db.Where("workspace_id = ?", las.WorkspaceID).Take(&saved).Error; err != nil || !reflect.DeepEqual(saved, las) {
		t.Fatal("已有 LAS 连接被更改")
	}
	var marker int
	if err := db.Table("pilas_private_notes").Pluck("marker", &marker).Error; err != nil || marker != 42 {
		t.Fatal("未知表必须原样保留")
	}
	logs := output.String()
	if strings.Count(logs, "migration.step_applied") != 1 ||
		!strings.Contains(logs, "archive_operator_verifications") ||
		!strings.Contains(logs, "mig_fixture") ||
		strings.Contains(logs, "private-") || strings.Contains(logs, "fixture-ciphertext") {
		t.Fatal("归档应仅记录一次带迁移编号的脱敏成功事件")
	}
}

// TestConcurrentIncrementalMigration 验证上一版缺少 LAS 表时，并发升级只建表和归档一次。
func TestConcurrentIncrementalMigration(t *testing.T) {
	db, row := verificationWorkspace(t)
	if err := db.Migrator().DropTable(&entity.LASConnection{}); err != nil {
		t.Fatal("还原旧版结构失败")
	}
	if err := migration.Check(t.Context(), db); err == nil {
		t.Fatal("缺少 LAS 连接表时网关必须拒绝启动")
	}
	var workers sync.WaitGroup
	for range 3 {
		workers.Go(func() {
			if err := migration.Apply(t.Context(), db); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if err := migration.Check(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	requireVerification(t, db, archiveTable, row)
	assertRowCount(t, db, &entity.LASConnection{}, 0)
}

// TestIncrementalRollback 验证归档重名和归档后复核失败均回滚全部 DDL，不记成功。
func TestIncrementalRollback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		conflict string
		reason   string
	}{
		{
			name:     "归档名已占用",
			conflict: "CREATE TABLE archive_pilas_operator_verifications AS SELECT 42 AS marker",
			reason:   "42P07",
		},
		{
			name:     "必需表缺失",
			conflict: "DROP TABLE pilas_operators",
			reason:   "缺少表 pilas_operators",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, row := verificationWorkspace(t)
			if err := db.Migrator().DropTable(&entity.LASConnection{}); err != nil {
				t.Fatal("还原旧版结构失败")
			}
			if err := db.Exec(tc.conflict).Error; err != nil {
				t.Fatal("建立冲突夹具失败")
			}
			var output bytes.Buffer
			ctx := logging.WithLogger(t.Context(), logging.New(&output))
			err := migration.Apply(ctx, db)
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("未定位升级冲突：%v", err)
			}
			if output.Len() != 0 || db.Migrator().HasTable(&entity.LASConnection{}) {
				t.Fatal("失败迁移不得提交建表或记录成功")
			}
			requireVerification(t, db, sourceTable, row)
			if tc.reason == "42P07" {
				var marker int
				if err := db.Table(archiveTable).Pluck("marker", &marker).Error; err != nil || marker != 42 {
					t.Fatal("禁止覆盖已有归档")
				}
			}
		})
	}
}

// TestUnknownMigrationSource 验证同名异构表不被归档，当前工作台丢表时不凭空补建。
func TestUnknownMigrationSource(t *testing.T) {
	db, row := verificationWorkspace(t)
	if err := db.Exec("ALTER TABLE pilas_operator_verifications ADD COLUMN unrelated text").Error; err != nil {
		t.Fatal("构造同名异构表失败")
	}
	if err := migration.Check(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(t.Context(), db); err == nil || !strings.Contains(err.Error(), "待归档表") {
		t.Fatal("同名异构表应中止迁移")
	}
	requireVerification(t, db, sourceTable, row)
	if err := db.Migrator().RenameTable(sourceTable, "pilas_custom"); err != nil {
		t.Fatal("创建自定义表失败")
	}
	if err := db.Migrator().DropTable(&entity.LASConnection{}); err != nil {
		t.Fatal("创建丢表夹具失败")
	}
	if err := migration.Apply(t.Context(), db); err == nil || !strings.Contains(err.Error(), "缺少表 pilas_las_connections") {
		t.Fatal("没有明确来源时不得自动恢复丢失的表")
	}
	requireVerification(t, db, "pilas_custom", row)
}

// TestTaskCenterUpgrade 从两张未引入列表批次的回执表升级并验证并发重复执行保留原数据。
func TestTaskCenterUpgrade(t *testing.T) {
	db := testdb.Open(t).WithContext(t.Context())
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	task := entity.OperatorTask{WorkspaceID: domain.WorkspaceID, ID: domain.ID("task_"), Status: "COMPLETED", Input: []byte("fixture")}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal("无法写入历史回执")
	}
	if err := db.Migrator().DropColumn(&entity.OperatorTask{}, "CenterBatch"); err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(t.Context(), db); err == nil {
		t.Fatal("单表缺列不得按旧版升级")
	}
	if err := db.Migrator().DropColumn(&entity.WorkflowRun{}, "CenterBatch"); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			if err := migration.Apply(t.Context(), db); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	var saved entity.OperatorTask
	if err := db.Where("workspace_id = ? AND id = ?", task.WorkspaceID, task.ID).Take(&saved).Error; err != nil || saved.CenterBatch != nil || string(saved.Input) != "fixture" {
		t.Fatal("升级后历史回执应原样保留并默认可见")
	}
}

// TestResumeOriginUpgrade 复现旧工作台结构，验证有在途任务时回滚，收束后可以重复升级。
func TestResumeOriginUpgrade(t *testing.T) {
	db := testdb.Open(t).WithContext(t.Context())
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	run := &entity.WorkflowRun{}
	if err := db.Migrator().DropColumn(run, "ResumeID"); err != nil {
		t.Fatal(err)
	}
	task := entity.OperatorTask{
		WorkspaceID: domain.WorkspaceID,
		ID:          domain.ID("task_"),
		Status:      "PENDING",
		Input:       []byte("fixture"),
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(t.Context(), db); err == nil || db.Migrator().HasColumn(run, "ResumeID") {
		t.Fatal("未收束时不能切换")
	}
	updated := db.Model(&entity.OperatorTask{}).Where("workspace_id = ? AND id = ? AND status = ?", task.WorkspaceID, task.ID, "PENDING").Update("status", "COMPLETED")
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatal("无法收束夹具任务")
	}
	for range 2 {
		if err := migration.Apply(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}
	if !db.Migrator().HasColumn(run, "ResumeID") || !db.Migrator().HasIndex(run, "pilas_workflow_successor") {
		t.Fatal("缺少续跑来源或唯一约束")
	}
}

// TestBatchUpgrade 验证成对增加批次表、重复执行、原数据保留与残缺结构拒绝。
func TestBatchUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	row := entity.Dataset{
		WorkspaceID: domain.WorkspaceID,
		ID:          "ds_existing", Name: "已有登记", Source: "UNBOUND", Format: entity.DatasetFormat,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropTable(&entity.DatasetPartition{}, &entity.DatasetBatch{}); err != nil {
		t.Fatal(err)
	}
	if migration.Check(ctx, db) == nil {
		t.Fatal("缺少分区表时不应允许网关启动")
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var kept entity.Dataset
	if err := db.Where("workspace_id = ? AND id = ?", row.WorkspaceID, row.ID).Take(&kept).Error; err != nil || kept.Name != row.Name {
		t.Fatal("已有登记丢失", err)
	}
	if err := db.Migrator().DropTable(&entity.DatasetPartition{}); err != nil {
		t.Fatal(err)
	}
	if migration.Apply(ctx, db) == nil || db.Migrator().HasTable(&entity.DatasetPartition{}) {
		t.Fatal("不得自动修复未知的残缺结构")
	}
}

// TestTrainingUpgrade 从完整批次结构增量建立计划表，网关检查不会隐式补表。
func TestTrainingUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropTable(&entity.TrainingPlan{}); err != nil {
		t.Fatal(err)
	}
	if migration.Check(ctx, db) == nil {
		t.Fatal("启动应拒绝缺失的计划表")
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	if err := migration.Check(ctx, db); err != nil {
		t.Fatal(err)
	}
}

// previousTraining 仅用于还原带有专用训练凭证的来源结构。
type previousTraining struct {
	entity.TrainingPlan
	AccessDigest *string    `gorm:"column:access_digest;type:char(64)"`
	ExpiresAt    *time.Time `gorm:"column:expires_at;type:timestamptz"`
}

// TestTrainingAccessUpgrade 确认升级旧发布保留记录，且不会默认为旧发布发放训练机授权。
func TestTrainingAccessUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	row := entity.TrainingPlan{
		WorkspaceID: "workspace", ID: "saved", Subject: "owner", Manifest: []byte(`{"version":1}`),
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"AccessDigest", "ExpiresAt"} {
		if err := db.Migrator().AddColumn(&previousTraining{}, field); err != nil {
			t.Fatal(err)
		}
	}
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	var got entity.TrainingPlan
	if err := db.Where("workspace_id = ? AND id = ?", row.WorkspaceID, row.ID).Take(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Subject != row.Subject || !bytes.Contains(got.Manifest, []byte("version")) || db.Migrator().HasColumn(&previousTraining{}, "AccessDigest") || db.Migrator().HasColumn(&previousTraining{}, "ExpiresAt") {
		t.Fatal("旧发布被改写或自动授权")
	}
}

// previousCapture 恢复历史采集授权列与工作台内唯一索引，仅用于迁移测试。
type previousCapture struct {
	WorkspaceID string `gorm:"column:workspace_id;type:text;uniqueIndex:pilas_capture_token,priority:1"`
	Digest      string `gorm:"column:digest;type:text;not null;uniqueIndex:pilas_capture_token,priority:2"`
}

// TableName 指向真实迁移表，避免在测试中用原始 SQL 修改结构。
func (previousCapture) TableName() string {
	return "pilas_captures"
}

// TestCaptureKeyUpgrade 验证迁移移除旧摘要和索引，保留已有录制和发起人。
func TestCaptureKeyUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	m := db.Migrator()
	if err := m.AddColumn(&previousCapture{}, "Digest"); err != nil {
		t.Fatal(err)
	}
	if err := m.CreateIndex(&previousCapture{}, "pilas_capture_token"); err != nil {
		t.Fatal(err)
	}
	user := entity.User{ID: "sender", Email: "key@example.test", Role: "user", PasswordHash: []byte("test")}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	row := map[string]any{
		"workspace_id": domain.WorkspaceID,
		"id":           "rec_kept",
		"owner":        user.ID,
		"name":         "未完成录制",
		"digest":       "test",
		"state":        "WAITING",
		"capture_id":   "",
		"parts":        0,
		"bytes":        0,
		"created_at":   time.Now(),
		"expires_at":   time.Now().Add(time.Hour),
	}
	if err := db.Model(&entity.Capture{}).Create(row).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var kept entity.Capture
	if err := db.Where("workspace_id = ? AND id = ?", domain.WorkspaceID, "rec_kept").Take(&kept).Error; err != nil {
		t.Fatal(err)
	}
	if kept.Owner != user.ID || m.HasColumn(&previousCapture{}, "Digest") || m.HasIndex(&previousCapture{}, "pilas_capture_token") {
		t.Fatal("原录制授权未正确迁移")
	}
}

// TestClientKeyUpgrade 验证原摘要完整保留，半升级结构拒绝迁移，重复执行不改写记录。
func TestClientKeyUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	row := entity.ClientToken{
		ID:          "client",
		WorkspaceID: domain.WorkspaceID,
		Digest:      strings.Repeat("a", 64),
		Name:        "采集",
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropColumn(&row, "ExpiresAt"); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropColumn(&row, "SecretCipher"); err != nil {
		t.Fatal(err)
	}
	if migration.Apply(ctx, db) == nil || db.Migrator().HasColumn(&row, "SecretCipher") {
		t.Fatal("不应自动修复残缺结构")
	}
	if err := db.Migrator().DropColumn(&row, "Owner"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var kept entity.ClientToken
	if err := db.Where("workspace_id = ? AND id = ?", row.WorkspaceID, row.ID).Take(&kept).Error; err != nil {
		t.Fatal(err)
	}
	if !kept.ExpiresAt.IsZero() || kept.Digest != row.Digest || kept.Owner != "" || kept.SecretCipher != nil {
		t.Fatal("旧 Key 的认证摘要或展示信息不正确")
	}
}

// TestJWTUpgrade 验证旧单会话和客户凭证不能在升级后使用，账号和历史引用保留。
func TestJWTUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"DROP TABLE pilas_auth_keys",
		"ALTER TABLE pilas_users ADD COLUMN auth_key char(64), ADD COLUMN auth_expires_at timestamptz, ADD CONSTRAINT pilas_user_auth_pair CHECK ((auth_key IS NULL) = (auth_expires_at IS NULL))",
		"CREATE UNIQUE INDEX idx_pilas_users_auth_key ON pilas_users(auth_key)",
		"ALTER TABLE pilas_client_tokens DROP COLUMN expires_at",
		"INSERT INTO pilas_users (id, email, name, role, password_hash, auth_key, auth_expires_at,created_at) VALUES ('user1','test@example.test','测试','user','hash',repeat('a',64),now()+interval '1 hour',now())",
		"INSERT INTO pilas_client_tokens (id, workspace_id, name, owner, digest, secret_cipher,created_at) VALUES ('old','workspace','旧凭证','user1',repeat('b',64),'cipher',now())",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var ok bool
	if err := db.Raw(`SELECT NOT EXISTS(SELECT 1 FROM pilas_auth_keys)
		AND EXISTS(SELECT 1 FROM pilas_users WHERE id='user1' AND password_hash='hash')
		AND EXISTS(SELECT 1 FROM pilas_client_tokens WHERE id='old' AND expires_at IS NULL)`).Scan(&ok).Error; err != nil || !ok {
		t.Fatal("升级未保留用户或未停用旧凭证", err)
	}
}

// TestWorkspaceKeyUpgrade 旧绑定不影响录制进度和发布清单，迁移可重复执行。
func TestWorkspaceKeyUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&entity.User{ID: "owner", Email: "owner@example.test", Role: "user", PasswordHash: []byte("test")},
		&entity.Capture{WorkspaceID: domain.WorkspaceID, ID: "rec", Owner: "owner", State: "RECEIVING", Parts: 4, ExpiresAt: time.Now().Add(time.Hour)},
		&entity.TrainingPlan{WorkspaceID: domain.WorkspaceID, ID: "plan", Subject: "owner", Manifest: []byte(`{"version":2}`)},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"pilas_captures", "pilas_training_plans"} {
		if err := db.Exec("ALTER TABLE " + table + " ADD COLUMN api_key_id text DEFAULT 'old'").Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var recording entity.Capture
	var plan entity.TrainingPlan
	if db.Take(&recording).Error != nil || recording.Parts != 4 || db.Take(&plan).Error != nil || !bytes.Contains(plan.Manifest, []byte("version")) ||
		db.Migrator().HasColumn(&recording, "api_key_id") || db.Migrator().HasColumn(&plan, "api_key_id") {
		t.Fatal("迁移未保留业务记录或未移除旧绑定")
	}
}

// TestDatasetCreatedAtUpgrade 验证旧登记只使用本工作台的创建回执，缺少依据时保留空值。
func TestDatasetCreatedAtUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	rows := []entity.Dataset{
		{WorkspaceID: "a", ID: "ds_old", Name: "登记", Source: "UNBOUND"},
		{WorkspaceID: "b", ID: "ds_old", Name: "登记", Source: "UNBOUND"},
	}
	if err := db.Create(&rows).Error; err != nil || rows[0].CreatedAt == nil {
		t.Fatal("新登记缺少创建时间", err)
	}
	if err := db.Migrator().DropColumn(&entity.Dataset{}, "CreatedAt"); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 3, 9, 55, 30, 0, time.UTC)
	if err := db.Create(&entity.Receipt{
		WorkspaceID: "a", Operation: "dataset.import", Subject: "user", Key: "import",
		Response: []byte(`{"dataset_id":"ds_old"}`), ExpiresAt: at.Add(24 * time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var saved []entity.Dataset
	if err := db.Order("workspace_id").Find(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 || saved[0].CreatedAt == nil || !saved[0].CreatedAt.Equal(at) || saved[1].CreatedAt != nil {
		t.Fatal("登记时间回填错误或跨工作台")
	}
}
