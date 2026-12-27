// 本文件只读查询当前 schema 的结构，不读取业务行或数据库版本记录。
package migration

import "gorm.io/gorm"

// catalogEntry 是一次系统目录扫描返回的表、列、索引或约束。
type catalogEntry struct {
	Relation      string
	Kind          string
	Name          string
	Detail        string
	Flag          bool
	Columns       string
	TargetColumns string
	Target        string
	OnDelete      string
}

// columnShape 保存实体要求的列类型与可空性。
type columnShape struct {
	dataType string
	notNull  bool
}

// foreignKeyShape 固定同 schema 内的引用目标、列顺序与删除规则。
type foreignKeyShape struct {
	target        string
	columns       string
	targetColumns string
	onDelete      string
}

// tableShape 按表归集字段、索引和约束，避免每个字段都单独访问数据库。
type tableShape struct {
	columns     map[string]columnShape
	indexes     map[string]bool
	primaryKey  string
	constraints map[string]string
	foreignKeys map[string]foreignKeyShape
}

// inspect 使用系统目录读取 GORM 存在性检查无法核验的结构信息。
func inspect(db *gorm.DB) (map[string]*tableShape, error) {
	const query = `WITH tables AS (
 SELECT oid, relnamespace, relname FROM pg_class
 WHERE relnamespace = current_schema()::regnamespace AND relkind IN ('r','p') AND starts_with(relname, 'pilas_')
 )
 SELECT t.relname AS relation, 'table' AS kind, '' AS name, '' AS detail,
        false AS flag, '' AS columns, '' AS target_columns, '' AS on_delete, '' AS target
 FROM tables t
 UNION ALL
 SELECT t.relname, 'column', a.attname, format_type(a.atttypid, a.atttypmod), a.attnotnull, '', '', '', ''
 FROM tables t JOIN pg_attribute a ON a.attrelid = t.oid WHERE a.attnum > 0 AND NOT a.attisdropped
 UNION ALL
 SELECT t.relname, 'index', i.relname, '', x.indisunique, '', '', '', ''
 FROM tables t JOIN pg_index x ON x.indrelid = t.oid
 JOIN pg_class i ON i.oid = x.indexrelid WHERE x.indisvalid AND NOT x.indisprimary
 UNION ALL
 SELECT t.relname, 'constraint', c.conname, c.contype::text, c.convalidated,
        coalesce((SELECT string_agg(a.attname, ',' ORDER BY k.position)
          FROM unnest(c.conkey) WITH ORDINALITY AS k(attnum, position)
          JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k.attnum), ''),
        coalesce((SELECT string_agg(a.attname, ',' ORDER BY k.position)
          FROM unnest(c.confkey) WITH ORDINALITY AS k(attnum, position)
          JOIN pg_attribute a ON a.attrelid = target.oid AND a.attnum = k.attnum), ''),
        CASE c.confdeltype WHEN 'r' THEN 'RESTRICT' WHEN 'c' THEN 'CASCADE'
             WHEN 'n' THEN 'SET NULL' WHEN 'd' THEN 'SET DEFAULT' ELSE '' END, coalesce(target.relname::text, '')
 FROM tables t JOIN pg_constraint c ON c.conrelid = t.oid
 LEFT JOIN pg_class target ON target.oid = c.confrelid AND target.relnamespace = t.relnamespace
 WHERE c.contype <> 'n'`
	var entries []catalogEntry
	if err := db.Raw(query).Scan(&entries).Error; err != nil {
		return nil, migrationError("读取数据库结构", err)
	}
	tables := make(map[string]*tableShape)
	for _, entry := range entries {
		table := tables[entry.Relation]
		if table == nil {
			table = &tableShape{
				columns:     make(map[string]columnShape),
				indexes:     make(map[string]bool),
				constraints: make(map[string]string),
				foreignKeys: make(map[string]foreignKeyShape),
			}
			tables[entry.Relation] = table
		}
		table.add(entry)
	}
	return tables, nil
}

// add 将目录条目归入所属表，保留未验证约束以便检查时拒绝。
func (table *tableShape) add(entry catalogEntry) {
	switch entry.Kind {
	case "column":
		table.columns[entry.Name] = columnShape{dataType: entry.Detail, notNull: entry.Flag}
	case "index":
		table.indexes[entry.Name] = entry.Flag
	case "constraint":
		if entry.Detail == "p" && entry.Flag {
			table.primaryKey = entry.Columns
			return
		}
		table.constraints[entry.Name] = ""
		if !entry.Flag {
			return
		}
		table.constraints[entry.Name] = entry.Detail
		if entry.Detail == "f" {
			table.foreignKeys[entry.Name] = foreignKeyShape{
				target:        entry.Target,
				columns:       entry.Columns,
				targetColumns: entry.TargetColumns,
				onDelete:      entry.OnDelete,
			}
		}
	}
}
