// 本文件验证显式迁移保留共享快照的位置与历史范围。
package migration_test

import (
	"encoding/json"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestMigrationPinsSnapshotLocation 模拟旧结构，只有共享快照补齐位置，重复迁移不覆盖。
func TestMigrationPinsSnapshotLocation(t *testing.T) {
	db := testdb.Open(t).WithContext(t.Context())
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	payload := json.RawMessage(`{"members":[],"objects":[]}`)
	for _, scope := range []string{domain.WorkspaceID, "legacy-account"} {
		row := entity.Dataset{Project: scope, ID: "same-dataset", Name: "Recording", Format: "LEROBOT_V3", Source: "KODO", ConnectionID: "connection", Bucket: "bucket", Prefix: "raw/original/"}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&entity.Snapshot{Project: scope, ID: "same-snapshot", DatasetID: row.ID, Members: payload}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, field := range []string{"ConnectionID", "Bucket", "Prefix"} {
		if err := db.Migrator().DropColumn(&entity.Snapshot{}, field); err != nil {
			t.Fatal(err)
		}
	}
	if err := migration.Check(t.Context(), db); err == nil {
		t.Fatal("旧快照缺少位置列时不应启动")
	}
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&entity.Dataset{}).Where("project = ? AND id = ?", domain.WorkspaceID, "same-dataset").Update("prefix", "raw/replacement/").Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := migration.Check(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{domain.WorkspaceID, "legacy-account"} {
		var snap entity.Snapshot
		if err := db.Where("project = ? AND id = ?", scope, "same-snapshot").Take(&snap).Error; err != nil {
			t.Fatal(err)
		}
		if !json.Valid(snap.Members) {
			t.Fatal("迁移必须保留快照载荷")
		}
		if scope == domain.WorkspaceID {
			if snap.ConnectionID != "connection" || snap.Bucket != "bucket" || snap.Prefix != "raw/original/" {
				t.Fatal("共享快照应保留迁移时的原位置")
			}
		} else if snap.ConnectionID != "" || snap.Bucket != "" || snap.Prefix != "" {
			t.Fatal("迁移不得更改个人范围的旧快照")
		}
	}
}
