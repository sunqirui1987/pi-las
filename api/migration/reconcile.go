// 本文件比较实体与数据库结构，只有显式迁移可执行 DDL。
package migration

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// Check 只读访问系统目录，缺项提示具体对象和修复命令。
func Check(ctx context.Context, db *gorm.DB) error {
	return reconcile(db.WithContext(ctx), false)
}

// reconcile 按依赖顺序处理当前实体，不触碰未注册的表。
func reconcile(db *gorm.DB, apply bool) error {
	tables, err := inspect(db)
	if err != nil {
		return err
	}
	for _, model := range schemaModels() {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return migrationError("解析工作台实体", err)
		}
		name := stmt.Schema.Table
		table := tables[name]
		if table == nil {
			if !apply {
				return missing(name)
			}
			if err := db.Migrator().CreateTable(model); err != nil {
				return migrationError("创建表 "+name, err)
			}
			continue
		}
		if err := table.sync(db, model, stmt.Schema, apply); err != nil {
			return err
		}
	}
	return pinSnapshotLocations(db, apply)
}

// missing 只显示由实体声明的结构名称。
func missing(name string) error {
	return fmt.Errorf("数据库结构缺少或需要更新 %s，请运行 make migrate", name)
}

// sync 只补已声明的缺项，已有字段不做隐式类型转换。
func (table *tableShape) sync(db *gorm.DB, model any, s *schema.Schema, apply bool) error {
	migrator := db.Migrator()
	for _, name := range s.DBNames {
		field := s.FieldsByDBName[name]
		if field.IgnoreMigration {
			continue
		}
		if actual, ok := table.columns[name]; ok {
			if actual != postgresType(db.Dialector.DataTypeOf(field)) {
				return fmt.Errorf("字段 %s.%s 类型冲突，请检查现有结构", s.Table, name)
			}
			continue
		}
		if !apply {
			return missing(s.Table + "." + name)
		}
		if err := migrator.AddColumn(model, name); err != nil {
			return migrationError("添加字段 "+s.Table+"."+name, err)
		}
	}
	for _, index := range s.ParseIndexes() {
		if table.indexes[index.Name] {
			continue
		}
		if !apply {
			return missing(index.Name)
		}
		if err := migrator.CreateIndex(model, index.Name); err != nil {
			return migrationError("创建索引 "+index.Name, err)
		}
	}
	if err := table.retireProjectKeys(db, model, s.Table, apply); err != nil {
		return err
	}
	if s.Table == "pilas_datasets" {
		if err := table.retireDatasetSourceCheck(db, model, apply); err != nil {
			return err
		}
	}
	if s.Table == "pilas_releases" {
		if err := table.retireReleaseModel(db, model, apply); err != nil {
			return err
		}
	}
	if s.Table == "pilas_assistant_settings" {
		if err := table.retireDefaultModel(db, model, apply); err != nil {
			return err
		}
	}
	if s.Table == "pilas_model_test_runs" {
		if err := table.retireModelTestSyntheticInput(db, model, apply); err != nil {
			return err
		}
	}
	for name := range s.ParseCheckConstraints() {
		if table.constraints[name] != "" {
			continue
		}
		if !apply {
			return missing(name)
		}
		if err := migrator.CreateConstraint(model, name); err != nil {
			return migrationError("添加检查约束 "+name, err)
		}
	}
	for _, relation := range s.Relationships.Relations {
		fk := relation.ParseConstraint()
		if fk == nil || fk.Schema != s || relation.Field.IgnoreMigration {
			continue
		}
		if target, exists := table.constraints[fk.Name]; exists {
			if target != fk.ReferenceSchema.Table {
				return fmt.Errorf("外键 %s 引用目标冲突", fk.Name)
			}
			continue
		}
		if !apply {
			return missing(fk.Name)
		}
		if err := migrator.CreateConstraint(model, fk.Name); err != nil {
			return migrationError("添加外键 "+fk.Name, err)
		}
	}
	return nil
}

// postgresType 将 GORM 实体中使用的 PostgreSQL 类型别名转为系统目录格式。
func postgresType(name string) string {
	switch name {
	case "timestamptz":
		return "timestamp with time zone"
	case "bool":
		return "boolean"
	case "int":
		return "integer"
	}
	name = strings.Replace(name, "varchar(", "character varying(", 1)
	return strings.Replace(name, "char(", "character(", 1)
}
