// 本文件只读查询当前 schema 的结构，不读取业务行或数据库版本记录。
package migration

import "gorm.io/gorm"

// catalogEntry 是实体与 PostgreSQL 对照所需的最小结构信息。
type catalogEntry struct {
	Relation string
	Kind     string
	Name     string
	Detail   string
}

// tableShape 按表归集字段、索引和约束，避免每个字段都单独访问数据库。
type tableShape struct {
	columns       map[string]string
	indexes       map[string]bool
	sourceDefault bool
	constraints   map[string]string
}

// inspect 使用系统目录一次区分真实表、索引和外键目标；GORM 的 HasConstraint 只返回名称是否存在。
func inspect(db *gorm.DB) (map[string]*tableShape, error) {
	const query = `WITH tables AS (
 SELECT oid, relname FROM pg_class
 WHERE relnamespace = current_schema()::regnamespace AND relkind IN ('r','p') AND starts_with(relname, 'pilas_')
 )
 SELECT t.relname AS relation, 'column' AS kind, a.attname AS name,
        format_type(a.atttypid, a.atttypmod) AS detail
 FROM tables t JOIN pg_attribute a ON a.attrelid = t.oid WHERE a.attnum > 0 AND NOT a.attisdropped
 UNION ALL
 SELECT t.relname, 'source_default', a.attname, '' FROM tables t JOIN pg_attribute a ON a.attrelid=t.oid
 WHERE t.relname='pilas_datasets' AND a.attname='source_run_id' AND a.atthasdef
 UNION ALL
 SELECT t.relname, 'index', i.relname, '' FROM tables t JOIN pg_index x ON x.indrelid=t.oid
 JOIN pg_class i ON i.oid=x.indexrelid WHERE x.indisvalid
 UNION ALL
 SELECT t.relname, 'constraint', c.conname, coalesce(target.relname::text, pg_get_constraintdef(c.oid))
 FROM tables t JOIN pg_constraint c ON c.conrelid=t.oid LEFT JOIN pg_class target ON target.oid=c.confrelid`
	var entries []catalogEntry
	if err := db.Raw(query).Scan(&entries).Error; err != nil {
		return nil, migrationError("读取数据库结构", err)
	}
	tables := make(map[string]*tableShape)
	for _, entry := range entries {
		table := tables[entry.Relation]
		if table == nil {
			table = &tableShape{
				columns:     make(map[string]string),
				indexes:     make(map[string]bool),
				constraints: make(map[string]string),
			}
			tables[entry.Relation] = table
		}
		switch entry.Kind {
		case "column":
			table.columns[entry.Name] = entry.Detail
		case "source_default":
			table.sourceDefault = true
		case "index":
			table.indexes[entry.Name] = true
		case "constraint":
			table.constraints[entry.Name] = entry.Detail
		}
	}
	return tables, nil
}
