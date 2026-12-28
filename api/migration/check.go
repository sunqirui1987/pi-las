// 本文件比较当前 GORM 实体与 PostgreSQL 结构，不修改数据库。
package migration

import (
	"context"
	"fmt"
	"strings"

	"github.com/sunqirui1987/pi-las/api/logging"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// Check 只读校验当前 schema；尚未初始化和结构不匹配分别提示处理方式。
func Check(ctx context.Context, db *gorm.DB) error {
	db = db.WithContext(ctx)
	tables, err := inspect(db)
	if err != nil {
		return err
	}
	if len(tables) == 0 {
		err := fmt.Errorf("工作台数据库尚未初始化，请运行 make migrate")
		return logging.Diagnose(err, logging.Failure{
			Component: "postgres", Operation: "check_schema", Reason: "schema_not_initialized", Detail: err.Error(),
		})
	}
	return checkSchema(db, tables)
}

// checkSchema 以当前实体为唯一结构来源，拒绝缺失或多余的 PI-LAS 对象。
func checkSchema(db *gorm.DB, tables map[string]*tableShape) error {
	models := schemaModels()
	for _, model := range models {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return migrationError("解析工作台实体", err)
		}
		s := stmt.Schema
		table := tables[s.Table]
		if table == nil {
			return incompatible("缺少表 " + s.Table)
		}
		if err := table.check(db, s); err != nil {
			return err
		}
	}
	if len(tables) != len(models) {
		return incompatible("存在未注册的 PI-LAS 表")
	}
	return nil
}

// incompatible 提示为当前工作台配置空 schema，不返回私有配置。
func incompatible(reason string) error {
	err := fmt.Errorf("工作台数据库结构不匹配：%s。请配置空 PostgreSQL schema 后运行 make migrate", reason)
	return logging.Diagnose(err, logging.Failure{
		Component: "postgres", Operation: "check_schema", Reason: "schema_mismatch", Detail: err.Error(),
	})
}

// check 对照表的字段、主键、具名索引和约束，额外对象也视为结构不匹配。
func (table *tableShape) check(db *gorm.DB, s *schema.Schema) error {
	columns := 0
	for _, name := range s.DBNames {
		field := s.FieldsByDBName[name]
		if field.IgnoreMigration {
			continue
		}
		columns++
		want := columnShape{
			dataType: postgresType(db.Dialector.DataTypeOf(field)),
			notNull:  field.NotNull || field.PrimaryKey,
		}
		if table.columns[name] != want {
			return incompatible("字段不符 " + s.Table + "." + name)
		}
	}
	if len(table.columns) != columns {
		return incompatible("存在未声明字段 " + s.Table)
	}
	indexes := s.ParseIndexes()
	for _, index := range indexes {
		actual, exists := table.indexes[index.Name]
		if !exists || actual != (index.Class == "UNIQUE") {
			return incompatible("索引不符 " + index.Name)
		}
	}
	if len(table.indexes) != len(indexes) {
		return incompatible("存在未声明索引 " + s.Table)
	}
	return table.checkConstraints(s)
}

// checkConstraints 核验主键和同 schema 内的外键范围、列顺序与删除规则。
func (table *tableShape) checkConstraints(s *schema.Schema) error {
	if table.primaryKey != strings.Join(s.PrimaryFieldDBNames, ",") {
		return incompatible("主键不符 " + s.Table)
	}
	checks := s.ParseCheckConstraints()
	for name := range checks {
		if table.constraints[name] != "c" {
			return incompatible("缺少检查约束 " + name)
		}
	}
	count := len(checks)
	for _, relation := range s.Relationships.Relations {
		fk := relation.ParseConstraint()
		if fk == nil || fk.Schema != s || relation.Field.IgnoreMigration {
			continue
		}
		count++
		want := foreignKeyShape{
			target:        fk.ReferenceSchema.Table,
			columns:       fieldNames(fk.ForeignKeys),
			targetColumns: fieldNames(fk.References),
			onDelete:      fk.OnDelete,
		}
		if table.constraints[fk.Name] != "f" || table.foreignKeys[fk.Name] != want {
			return incompatible("外键不符 " + fk.Name)
		}
	}
	if len(table.constraints) != count {
		return incompatible("存在未声明约束 " + s.Table)
	}
	return nil
}

// fieldNames 保留实体声明的复合键字段顺序。
func fieldNames(fields []*schema.Field) string {
	names := make([]string, 0, len(fields))
	for _, field := range fields {
		names = append(names, field.DBName)
	}
	return strings.Join(names, ",")
}

// postgresType 将实体使用的 PostgreSQL 类型别名转为系统目录格式。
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
