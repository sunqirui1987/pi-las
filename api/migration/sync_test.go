// 本文件验证单库同步不会重置账号或将历史项目资源授予账号。
package migration_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestSyncManagedAgentSettings 仅通过显式迁移移除旧模型列，保留凭证和既有助手绑定。
func TestSyncManagedAgentSettings(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	settings := entity.AssistantSettings{
		ID: "platform", Revision: "saved", BaseURL: "https://agent.qiniuapi.com",
		AgentID: "agent_fixture", Version: 4, EnvironmentID: "env_fixture", Credentials: []byte("encrypted-fixture"),
	}
	if err := db.WithContext(ctx).Create(&settings).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.WithContext(ctx).Exec("ALTER TABLE pilas_assistant_settings ADD COLUMN default_model_id text NOT NULL DEFAULT 'old/model'").Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Check(ctx, db); err == nil || !db.Migrator().HasColumn(&settings, "default_model_id") {
		t.Fatal("启动应提示迁移，不能修改数据库")
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	if err := migration.Check(ctx, db); err != nil || db.Migrator().HasColumn(&settings, "default_model_id") {
		t.Fatal("显式迁移应清理旧默认模型列")
	}
	var saved entity.AssistantSettings
	if err := db.WithContext(ctx).Where("id = ?", settings.ID).Take(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.BaseURL != settings.BaseURL || saved.Revision != settings.Revision || saved.AgentID != settings.AgentID || saved.Version != settings.Version || saved.EnvironmentID != settings.EnvironmentID || !bytes.Equal(saved.Credentials, settings.Credentials) {
		t.Fatal("不应修改已保存连接和助手绑定")
	}
}

// TestSyncProjectKeys 验证存量范围键原样保留，共享范围不需要伪造账号。
func TestSyncProjectKeys(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	owner := entity.User{
		ID: "account", Email: "owner@example.org", Name: "已有用户",
		Role: "user", PasswordHash: []byte("fixture"),
	}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatal(err)
	}
	// 仅在测试 schema 内重现旧项目所有权和额外必填列。
	for _, ddl := range []string{
		"CREATE TABLE pilas_migrations (version text PRIMARY KEY)",
		"CREATE TABLE pilas_projects (id text PRIMARY KEY)",
		"ALTER TABLE pilas_project_tokens ADD CONSTRAINT fk_pilas_project_tokens_project FOREIGN KEY (project_id) REFERENCES pilas_projects(id)",
		"ALTER TABLE pilas_datasets ADD COLUMN source_run_id text NOT NULL",
		"ALTER TABLE pilas_kodo_connections DROP COLUMN upload_origin",
		"ALTER TABLE pilas_datasets DROP CONSTRAINT pilas_dataset_format",
		"DROP INDEX pilas_datasets_unique_name",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Table("pilas_projects").Create(map[string]any{"id": "project"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("pilas_migrations").Create(map[string]any{"version": "previous"}).Error; err != nil {
		t.Fatal(err)
	}
	token := entity.ProjectToken{
		ID: "original", ProjectID: "project", Name: "历史令牌",
		Digest: strings.Repeat("a", 64), Actions: []string{"read"},
	}
	if err := db.Create(&token).Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Check(ctx, db); err == nil || !strings.Contains(err.Error(), "make migrate") {
		t.Fatal("只读检查应提示迁移")
	}
	if db.Migrator().HasColumn(&entity.KodoConnection{}, "upload_origin") || !db.Migrator().HasConstraint(&token, "fk_pilas_project_tokens_project") {
		t.Fatal("启动检查不得修改表结构")
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	if err := migration.Check(ctx, db); err != nil {
		t.Fatal(err)
	}
	var version string
	if err := db.Table("pilas_migrations").Pluck("version", &version).Error; err != nil || version != "previous" {
		t.Fatal("不应覆盖历史版本记录")
	}
	var original entity.ProjectToken
	if err := db.Where("project_id = ? AND id = ?", token.ProjectID, token.ID).Take(&original).Error; err != nil || original.Digest != token.Digest || original.ClientType != "" {
		t.Fatal("历史令牌必须原样保留")
	}
	var saved entity.User
	if err := db.Where("id = ?", owner.ID).Take(&saved).Error; err != nil || string(saved.PasswordHash) != string(owner.PasswordHash) {
		t.Fatal("同步不得修改账号密码")
	}
	token.ID = "new"
	token.Digest = strings.Repeat("b", 64)
	token.ProjectID = domain.WorkspaceID
	token.ClientType = "client"
	if err := db.Create(&token).Error; err != nil {
		t.Fatal("共享范围应能写入服务令牌")
	}
	data := entity.Dataset{Project: domain.WorkspaceID, ID: "one", Name: "recording", Format: "LEROBOT_V3"}
	if err := db.Create(&data).Error; err != nil {
		t.Fatal("历史必填列不得阻止新数据集写入")
	}
	data.ID = "duplicate"
	requireSQLState(t, db.Create(&data).Error, "23505")
	data.Name = "bad"
	data.Format = "JSONL"
	requireSQLState(t, db.Create(&data).Error, "23514")
}

// TestSyncDatasetSourceCheck 更新现有来源约束，保留原录制并支持待绑定记录。
func TestSyncDatasetSourceCheck(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	const oldCheck = "ALTER TABLE pilas_datasets ADD CONSTRAINT pilas_dataset_source_kind CHECK (source IN ('','KODO','UPLOAD','TARGET') AND (source <> 'TARGET' OR episodes IS NULL))"
	for _, ddl := range []string{"ALTER TABLE pilas_datasets DROP CONSTRAINT pilas_dataset_binding_state", oldCheck} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	old := entity.Dataset{Project: domain.WorkspaceID, ID: "ds_old", Name: "原录制", Source: "KODO", Format: "LEROBOT_V3", ConnectionID: "source", Bucket: "samples", Prefix: "raw/"}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Check(ctx, db); err == nil || !db.Migrator().HasConstraint(&old, "pilas_dataset_source_kind") {
		t.Fatal("启动应要求显式迁移，且不改变旧约束")
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	if err := migration.Check(ctx, db); err != nil {
		t.Fatal(err)
	}
	var saved entity.Dataset
	if err := db.Where("project = ? AND id = ?", old.Project, old.ID).Take(&saved).Error; err != nil || saved.Source != old.Source || saved.Prefix != old.Prefix {
		t.Fatalf("旧录制记录未保留：%v", err)
	}
	target := entity.Dataset{Project: domain.WorkspaceID, ID: "ds_new", Name: "保存目标", Source: "TARGET", Format: "LEROBOT_V3", ConnectionID: "result", Bucket: "samples", Prefix: "results/ds_new/"}
	if err := db.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&target).Update("episodes", 1).Error; err == nil {
		t.Fatal("待写入目标不能带已写入 Episode 数")
	}
	unbound := entity.Dataset{Project: domain.WorkspaceID, ID: "ds_unbound", Name: "待绑定", Source: "UNBOUND", Format: "LEROBOT_V3"}
	if err := db.Create(&unbound).Error; err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, db.Model(&unbound).Update("prefix", "raw/").Error, "23514")
}
