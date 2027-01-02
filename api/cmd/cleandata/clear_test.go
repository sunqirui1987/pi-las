package main

import (
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestClearData 使用临时 schema，验证范围、在途保护、事务回滚及重复清理。
func TestClearData(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	const ws = domain.WorkspaceID
	key, session, recording := "key", strings.Repeat("s", 64), "recording"
	expiry := time.Now().Add(time.Hour)
	file := entity.CloudFile{ObjectKey: "video", Size: 123, Digest: strings.Repeat("a", 64)}
	keep := []any{
		&entity.User{ID: "admin", Email: "admin@example.test", Role: "platform_admin", PasswordHash: []byte("test")},
		&entity.AuthKey{UserID: "admin", Digest: session, ExpiresAt: expiry},
		&entity.ClientToken{ID: key, WorkspaceID: ws, Owner: "admin", Digest: "digest", SecretCipher: []byte("test")},
		&entity.KodoConnection{ID: "kodo", WorkspaceID: ws, Credentials: []byte("test")},
		&entity.ModelConnection{WorkspaceID: ws, Credentials: []byte("test")},
		&entity.LASConnection{WorkspaceID: ws, Credentials: []byte("test")},
		&entity.Capture{WorkspaceID: ws, ID: recording, Owner: "admin", State: "SEALED", APIKeyID: &key},
		&entity.CaptureFile{WorkspaceID: ws, RecordingID: recording, Path: "video", CloudFile: file},
		&entity.CapturePart{WorkspaceID: ws, RecordingID: recording, EndNS: 1, Samples: 1, CloudFile: file},
		&entity.WorkNode{WorkspaceID: ws, ID: "node", Draft: []byte("{}")},
		&entity.Receipt{WorkspaceID: ws, Operation: "capture.finish", Key: "finish"},
		&entity.Receipt{WorkspaceID: "other", Operation: "training.plan", Key: "other"},
		&entity.Dataset{WorkspaceID: "other", ID: "data", Source: "UNBOUND", Name: "other"},
	}
	episodes := 1
	remove := []any{
		&entity.Dataset{WorkspaceID: ws, ID: "data", Name: "source", Source: "CAPTURE", Format: entity.DatasetFormat, RecordingID: &recording, Episodes: &episodes},
		&entity.WorkflowDefinition{WorkspaceID: ws, ID: "flow", Creator: "admin", Graph: []byte("{}")},
		&entity.WorkflowRelease{WorkspaceID: ws, WorkflowID: "flow", Version: 1, Graph: []byte("{}")},
		&entity.WorkflowRun{WorkspaceID: ws, WorkflowID: "flow", ReleaseVersion: 1, ID: "run", Mode: "all", Snapshot: []byte("{}"), Status: "COMPLETED", EndedAt: &expiry},
		&entity.OperatorTask{WorkspaceID: ws, ID: "task", Status: "RUNNING", Input: []byte("{}")},
		&entity.DepthPreview{WorkspaceID: ws, TaskID: "task", File: file},
		&entity.TrainingPlan{WorkspaceID: ws, ID: "plan", APIKeyID: &key, Manifest: []byte("{}")},
	}
	for _, op := range []string{"dataset.import", "workflow.run", "operator.submit.console", "training.plan", "capture.register", "task_center.hide"} {
		remove = append(remove, &entity.Receipt{WorkspaceID: ws, Operation: op, Key: "request"})
	}
	for _, row := range append(keep, remove...) {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("%T: %v", row, err)
		}
	}
	// 整行对比，防止仅保留账号 ID 却清空会话或更改加密凭证。
	snapshot := func() string {
		t.Helper()
		var data string
		if err := db.Raw(`SELECT jsonb_build_array(
            (SELECT jsonb_agg(t ORDER BY id) FROM pilas_users t),
            (SELECT jsonb_agg(t) FROM pilas_auth_keys t),
            (SELECT jsonb_agg(t) FROM pilas_client_tokens t),
            (SELECT jsonb_agg(t) FROM pilas_model_connections t),
            (SELECT jsonb_agg(t) FROM pilas_las_connections t),
            (SELECT jsonb_agg(t) FROM pilas_kodo_connections t),
            (SELECT jsonb_agg(t ORDER BY operator_id) FROM pilas_operators t),
            (SELECT jsonb_agg(t) FROM pilas_captures t),
            (SELECT jsonb_agg(t) FROM pilas_capture_files t),
            (SELECT jsonb_agg(t) FROM pilas_capture_parts t),
            (SELECT jsonb_agg(t) FROM pilas_work_nodes t),
            (SELECT jsonb_agg(t ORDER BY key) FROM pilas_receipts t WHERE key <> 'request'),
            (SELECT jsonb_agg(t) FROM pilas_datasets t WHERE workspace_id='other'))::text`).Scan(&data).Error; err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := snapshot()
	clear := store.NewDatabase(db).ClearData
	check := func(want int64) {
		t.Helper()
		if snapshot() != before {
			t.Fatal("修改了受保护的数据")
		}
		for _, row := range remove {
			var n int64
			q := db.Model(row).Where("workspace_id = ?", ws)
			if receipt, ok := row.(*entity.Receipt); ok {
				q = q.Where("operation = ?", receipt.Operation)
			}
			if err := q.Count(&n).Error; err != nil || n != want {
				t.Fatalf("%T 有 %d 行，预期 %d：%v", row, n, want, err)
			}
		}
	}
	if err := clear(ctx); err == nil || !strings.Contains(err.Error(), "运行中") {
		t.Fatal("没有保护在途任务", err)
	}
	check(1)
	for _, sql := range []string{
		"UPDATE pilas_operator_tasks SET status='COMPLETED'",
		"CREATE TABLE external_ref (workspace_id text, id text, FOREIGN KEY (workspace_id,id) REFERENCES pilas_datasets(workspace_id,id))",
		"INSERT INTO external_ref VALUES ('workspace','data')",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := clear(ctx); err == nil {
		t.Fatal("应拒绝删除外部表引用的数据集")
	}
	check(1)
	if err := db.Exec("DELETE FROM external_ref").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := clear(ctx); err != nil {
			t.Fatal(err)
		}
		check(0)
	}
}
