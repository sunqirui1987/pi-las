// 本文件验证已废弃邀请表的原地归档和冲突回滚。
package migration_test

import (
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// invitationFixture 仅在临时 schema 重现原邀请表。
type invitationFixture struct {
	Digest     string       `gorm:"column:digest;type:char(64);primaryKey"`
	Email      string       `gorm:"column:email;type:varchar(254);not null"`
	IssuedBy   string       `gorm:"column:issued_by;type:text;not null"`
	Issuer     *entity.User `gorm:"foreignKey:IssuedBy;references:ID;constraint:pilas_invitation_issuer_fk,OnDelete:RESTRICT"`
	ExpiresAt  time.Time    `gorm:"column:expires_at;not null"`
	CreatedAt  time.Time    `gorm:"column:created_at;not null"`
	AcceptedAt *time.Time   `gorm:"column:accepted_at"`
}

// TableName 返回邀请实体对应的独立表名。
func (invitationFixture) TableName() string {
	return "pilas_invitations"
}

// TestInvitationArchive 验证归档遇到冲突或来源漂移不改原表，成功后可重复迁移。
func TestInvitationArchive(t *testing.T) {
	const archive = "archive_pilas_invitations"
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	admin := entity.User{
		ID:           "issuer",
		Name:         "平台管理员",
		Email:        "admin@example.test",
		Role:         "platform_admin",
		PasswordHash: []byte("fixture"),
	}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal("无法创建原工作台管理员")
	}
	row := invitationFixture{
		Digest:    strings.Repeat("a", 64),
		Email:     "pending@example.test",
		IssuedBy:  admin.ID,
		ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := db.Migrator().CreateTable(&row); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal("无法写入归档夹具")
	}
	if err := migration.Check(ctx, db); err != nil || !db.Migrator().HasTable(&row) {
		t.Fatal("只读检查不得改动邀请表")
	}
	if err := db.Exec("CREATE TABLE archive_pilas_invitations AS SELECT 1 AS marker").Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(ctx, db); err == nil {
		t.Fatal("归档表重名时应拒绝迁移")
	}
	assertRowCount(t, db, &row, 1)
	if err := db.Migrator().DropTable(archive); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().RenameColumn(&row, "email", "unknown_email"); err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(ctx, db); err == nil || db.Migrator().HasTable(archive) {
		t.Fatal("不得归档结构不符的同名表")
	}
	if err := db.Migrator().RenameColumn(&row, "unknown_email", "email"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var saved invitationFixture
	err := db.Table(archive).Where("digest = ?", row.Digest).Take(&saved).Error
	if err != nil || saved.IssuedBy != admin.ID || saved.Email != row.Email || db.Migrator().HasTable(&row) {
		t.Fatal("旧表应原地改名并保留原引用与记录")
	}
	assertRowCount(t, db, &entity.User{}, 1)
}

// TestAdministratorUpgrade 仅解除原角色唯一限制，冲突时同时回滚索引删除与邀请归档。
func TestAdministratorUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t).WithContext(ctx)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	const index = "pilas_platform_admin"
	// 夹具按原发布条件重建同名部分索引，另用不同谓词验证拒绝分支。
	if err := db.Exec("CREATE UNIQUE INDEX pilas_platform_admin ON pilas_users (role) WHERE role = 'user'").Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(ctx, db); err == nil || !db.Migrator().HasIndex(&entity.User{}, index) {
		t.Fatal("禁止删除条件不匹配的同名索引")
	}
	if err := db.Migrator().DropIndex(&entity.User{}, index); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE UNIQUE INDEX pilas_platform_admin ON pilas_users (role) WHERE role = 'platform_admin'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().CreateTable(&invitationFixture{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE archive_pilas_invitations AS SELECT 1 AS marker").Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Apply(ctx, db); err == nil || !db.Migrator().HasIndex(&entity.User{}, index) {
		t.Fatal("邀请归档冲突时必须回滚账号索引变更")
	}
	if err := db.Migrator().DropTable("archive_pilas_invitations"); err != nil {
		t.Fatal(err)
	}
	if err := migration.Check(ctx, db); err == nil {
		t.Fatal("网关只读检查不能跳过单管理员索引迁移")
	}
	for range 2 {
		if err := migration.Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	if db.Migrator().HasIndex(&entity.User{}, index) || !db.Migrator().HasTable("archive_pilas_invitations") {
		t.Fatal("迁移后应允许创建多位管理员并归档邀请表")
	}
}
