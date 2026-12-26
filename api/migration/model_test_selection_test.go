// 本文件验证模型测试迁移保留旧行、删除合成输入列，并约束后续真实数据集测试。
package migration_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestSyncModelTestSelection 验证废弃列可删除，旧行不回填且新写入必须固定完整绑定。
func TestSyncModelTestSelection(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	operator := entity.OperatorVersion{Project: domain.WorkspaceID, OperatorID: "op", Version: "1", Public: json.RawMessage("{}"), CreatedAt: time.Now().UTC()}
	if err := db.Create(&operator).Error; err != nil {
		t.Fatal(err)
	}
	legacyDDL := []string{
		"ALTER TABLE pilas_model_test_runs DROP CONSTRAINT pilas_model_test_selection_check",
		"ALTER TABLE pilas_model_test_runs DROP CONSTRAINT pilas_model_test_output_check",
		"ALTER TABLE pilas_model_test_runs ADD COLUMN source text NOT NULL DEFAULT 'console_session'",
		"ALTER TABLE pilas_model_test_runs ADD COLUMN sample text NOT NULL DEFAULT ''",
		"ALTER TABLE pilas_model_test_runs ADD CONSTRAINT pilas_model_test_source_check CHECK (source IN ('console_session', 'project_token'))",
		"ALTER TABLE pilas_model_test_runs ADD CONSTRAINT pilas_model_test_selection_check CHECK ((dataset_id = '' AND sample_id = '' AND input_revision = '' AND camera_key = '' AND sample <> '') OR (dataset_id <> '' AND sample_id <> '' AND input_revision <> '' AND camera_key <> '' AND sample = '' AND source = 'console_session'))",
		`ALTER TABLE pilas_model_test_runs ADD CONSTRAINT pilas_model_test_output_check CHECK (
			(snapshot_id = '' AND target_connection_id = '' AND target_bucket = '' AND target_prefix = '' AND result IS NULL)
			OR (
				snapshot_id <> '' AND dataset_id <> '' AND target_connection_id <> '' AND target_bucket <> ''
				AND (
					(status = 'SUCCEEDED' AND result IS NOT NULL AND jsonb_typeof(result) = 'object')
					OR (status <> 'SUCCEEDED' AND result IS NULL)
				)
			)
		)`,
	}
	for _, statement := range legacyDDL {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	original := map[string]any{
		"project": domain.WorkspaceID, "id": "old", "operator_id": operator.OperatorID, "version": operator.Version,
		"source": "console_session", "created_by": "admin", "sample": "pick_success",
		"dataset_id": "", "sample_id": "", "input_revision": "", "camera_key": "", "snapshot_id": "",
		"target_connection_id": "", "target_bucket": "", "target_prefix": "", "result": nil,
		"status": "SUCCEEDED", "phase": "POSTED", "connection_revision": "", "session_id": "",
		"message_id": "", "label": "success", "failure_code": "", "lease_token": "", "lease_until": nil,
		"created_at": time.Now().UTC(),
	}
	if err := db.Table("pilas_model_test_runs").Create(original).Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Check(ctx, db); err == nil {
		t.Fatal("废弃列存在时启动检查应要求显式迁移")
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var saved struct {
		ID    string
		Label string
	}
	if err := db.Table("pilas_model_test_runs").Select("id", "label").Where("project = ? AND id = ?", domain.WorkspaceID, "old").Take(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.ID != "old" || saved.Label != "success" {
		t.Fatal("迁移必须保留旧模型测试行及其非废弃字段")
	}
	for _, column := range []string{"source", "sample"} {
		if db.Migrator().HasColumn(&entity.ModelTestRun{}, column) {
			t.Fatalf("废弃字段 %s 未删除", column)
		}
	}
	var constraints []struct {
		Name       string
		Definition string
		Validated  bool
	}
	if err := db.Raw("SELECT conname AS name, pg_get_constraintdef(oid) AS definition, convalidated AS validated FROM pg_constraint WHERE conrelid = 'pilas_model_test_runs'::regclass AND conname IN ('pilas_model_test_selection_check', 'pilas_model_test_output_check') ORDER BY conname").Scan(&constraints).Error; err != nil {
		t.Fatal(err)
	}
	if len(constraints) != 2 {
		t.Fatal("模型测试必须同时具有输入和输出约束")
	}
	for _, constraint := range constraints {
		if constraint.Validated {
			t.Fatalf("约束 %s 必须保持 NOT VALID，以保留历史行", constraint.Name)
		}
		if constraint.Name == "pilas_model_test_output_check" && strings.Contains(constraint.Definition, "snapshot_id = ''") {
			t.Fatal("输出约束不得保留允许空输入的历史分支")
		}
	}
	complete := entity.ModelTestRun{
		Project: domain.WorkspaceID, ID: "new", OperatorID: operator.OperatorID, Version: operator.Version, CreatedBy: "admin",
		DatasetID: "recording", SampleID: "episode", InputRevision: "revision", CameraKey: "cam", SnapshotID: "snapshot",
		TargetConnectionID: "result", TargetBucket: "bucket", TargetPrefix: "results/", Status: "QUEUED", Phase: "PENDING",
		CreatedAt: time.Now().UTC(),
	}
	incomplete := complete
	incomplete.ID = "incomplete"
	incomplete.TargetPrefix = ""
	requireSQLState(t, db.Create(&incomplete).Error, "23514")
	if err := db.Create(&complete).Error; err != nil {
		t.Fatal("完整真实数据集绑定应允许写入", err)
	}
	succeeded := complete
	succeeded.ID = "succeeded"
	succeeded.Status = "SUCCEEDED"
	requireSQLState(t, db.Create(&succeeded).Error, "23514")
	succeeded.Result = json.RawMessage(`null`)
	requireSQLState(t, db.Create(&succeeded).Error, "23514")
	succeeded.Result = json.RawMessage(`{"reference":{"dataset_id":"succeeded"}}`)
	if err := db.Create(&succeeded).Error; err != nil {
		t.Fatal("成功状态应允许保存 JSON 对象结果", err)
	}
	failed := complete
	failed.ID = "failed"
	failed.Status = "FAILED"
	failed.Result = json.RawMessage(`{}`)
	requireSQLState(t, db.Create(&failed).Error, "23514")
	failed.Result = nil
	if err := db.Create(&failed).Error; err != nil {
		t.Fatal("失败状态应只保存 SQL NULL 结果", err)
	}
}
