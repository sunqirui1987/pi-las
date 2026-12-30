// 本文件按发布顺序声明已有工作台允许的结构变更，不推断未知表的用途。
package migration

import (
	"maps"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
)

const (
	singleAdminIndex    = "pilas_platform_admin"
	invitationTable     = "pilas_invitations"
	invitationArchive   = "archive_pilas_invitations"
	verificationTable   = "pilas_operator_verifications"
	verificationArchive = "archive_pilas_operator_verifications"
)

// applyIncremental 在迁移事务锁内按来源结构执行升级，返回本次实际执行的步骤。
func applyIncremental(tx *gorm.DB, tables map[string]*tableShape) ([]string, error) {
	steps, err := archiveVerification(tx, tables)
	if err != nil {
		return nil, err
	}
	if users := tables["pilas_users"]; users != nil && users.indexes[singleAdminIndex] {
		if err := removeSingleAdminIndex(tx, users); err != nil {
			return nil, err
		}
		steps = append(steps, "allow_multiple_admins")
	}
	if table := tables[invitationTable]; table != nil {
		if err := archiveInvitations(tx, table); err != nil {
			return nil, err
		}
		steps = append(steps, "archive_invitations")
	}
	if run := tables["pilas_workflow_runs"]; run != nil {
		if _, found := run.columns["resume_id"]; !found {
			if err := addResumeOrigin(tx, run); err != nil {
				return nil, err
			}
			steps = append(steps, "workflow_resume_origin")
		}
	}
	// 来源明细成对引入。仅两张表均不存在且父表完整时允许升级，缺单表交给最终检查拒绝。
	inputs := &entity.WorkflowRunInput{}
	sources := &entity.DatasetResultSource{}
	if tables[inputs.TableName()] == nil && tables[sources.TableName()] == nil && tables["pilas_users"] != nil {
		for _, parent := range []any{&entity.DatasetResult{}, &entity.WorkflowRun{}} {
			stmt := &gorm.Statement{DB: tx}
			if err := stmt.Parse(parent); err != nil {
				return nil, migrationError("解析多输入来源表", err)
			}
			original := tables[stmt.Schema.Table]
			if original == nil {
				return nil, incompatible("缺少工作流或数据集结果父表")
			}
			shape := *original
			shape.columns = maps.Clone(original.columns)
			if _, ok := parent.(*entity.WorkflowRun); ok {
				if _, found := shape.columns["center_batch"]; !found {
					shape.columns["center_batch"] = columnShape{dataType: "text"}
				}
			}
			if err := shape.check(tx, stmt.Schema); err != nil {
				return nil, err
			}
		}
		var active int64
		if err := tx.Model(&entity.WorkflowRun{}).Where("ended_at IS NULL").Count(&active).Error; err != nil {
			return nil, migrationError("复核在途工作流", err)
		}
		if active != 0 {
			return nil, incompatible("请先等待在途工作流收束再升级多输入结构")
		}
		if err := tx.Migrator().CreateTable(inputs, sources); err != nil {
			return nil, migrationError("创建工作流输入和录制来源表", err)
		}
		steps = append(steps, "workflow_data_sources")
	}
	// 两类回执必须同时来自未支持隐藏的版本。部分缺列交由最终结构检查拒绝。
	task := &entity.OperatorTask{}
	run := &entity.WorkflowRun{}
	models := []any{task, run}
	for _, model := range models {
		stmt := &gorm.Statement{DB: tx}
		if err := stmt.Parse(model); err != nil {
			return nil, migrationError("解析任务中心来源结构", err)
		}
		table := tables[stmt.Schema.Table]
		if table == nil {
			return steps, nil
		}
		if _, exists := table.columns["center_batch"]; exists {
			return steps, nil
		}
		// 仅补齐待增加列的内存副本，复用严格的字段、索引与外键校验。
		source := *table
		source.columns = maps.Clone(table.columns)
		source.columns["center_batch"] = columnShape{dataType: "text"}
		if err := source.check(tx, stmt.Schema); err != nil {
			return nil, err
		}
	}
	for _, model := range models {
		if err := tx.Migrator().AddColumn(model, "CenterBatch"); err != nil {
			return nil, migrationError("新增任务中心隐藏批次", err)
		}
	}
	return append(steps, "add_task_center_batch"), nil
}

// archiveVerification 识别并归档已废弃的算子验证表。
func archiveVerification(tx *gorm.DB, tables map[string]*tableShape) ([]string, error) {
	// 上一版移除了算子验证要求，同时引入 LAS 连接。旧表是这次升级的依据，
	// 当前工作台意外丢失连接表时不能用空表掩盖数据丢失。
	verification := tables[verificationTable]
	if verification == nil {
		return nil, nil
	}
	if !matchesVerificationTable(verification) {
		return nil, incompatible("待归档表 pilas_operator_verifications 与已知结构不符")
	}
	var steps []string
	las := &entity.LASConnection{}
	if tables[las.TableName()] == nil {
		if err := tx.Migrator().CreateTable(las); err != nil {
			return nil, migrationError("新增 LAS 连接表", err)
		}
		steps = append(steps, "create_las_connections")
	}
	// 原地改名保留记录、索引和权限。目标名被占用时由 PostgreSQL 拒绝并回滚整次迁移。
	if err := tx.Migrator().RenameTable(verificationTable, verificationArchive); err != nil {
		return nil, migrationError("归档算子验证表到 "+verificationArchive, err)
	}
	return append(steps, "archive_operator_verifications"), nil
}

// matchesVerificationTable 只识别已发布的旧表形状，避免归档同名的自定义表。
func matchesVerificationTable(table *tableShape) bool {
	requiredText := columnShape{dataType: "text", notNull: true}
	columns := map[string]columnShape{
		"workspace_id":        requiredText,
		"operator_id":         requiredText,
		"connection_revision": requiredText,
		"config_revision":     requiredText,
	}
	return table.primaryKey == "workspace_id,operator_id" &&
		maps.Equal(table.columns, columns) &&
		len(table.constraints) == 0 &&
		len(table.indexes) == 0
}

// archiveInvitations 只归档完整匹配原发布结构的邀请表，保留签发记录和账号引用。
func archiveInvitations(tx *gorm.DB, table *tableShape) error {
	requiredTime := columnShape{dataType: "timestamp with time zone", notNull: true}
	columns := map[string]columnShape{
		"digest":      {dataType: "character(64)", notNull: true},
		"email":       {dataType: "character varying(254)", notNull: true},
		"issued_by":   {dataType: "text", notNull: true},
		"expires_at":  requiredTime,
		"created_at":  requiredTime,
		"accepted_at": {dataType: "timestamp with time zone"},
	}
	const issuerKey = "pilas_invitation_issuer_fk"
	issuer := foreignKeyShape{
		target:        "pilas_users",
		columns:       "issued_by",
		targetColumns: "id",
		onDelete:      "RESTRICT",
	}
	matchesIssuer := len(table.constraints) == 1 && table.constraints[issuerKey] == "f" && table.foreignKeys[issuerKey] == issuer
	if table.primaryKey != "digest" || !maps.Equal(table.columns, columns) || len(table.indexes) != 0 || !matchesIssuer {
		return incompatible("待归档表 pilas_invitations 与已知结构不符")
	}
	if err := tx.Migrator().RenameTable(invitationTable, invitationArchive); err != nil {
		return migrationError("归档成员邀请表到 "+invitationArchive, err)
	}
	return nil
}

// removeSingleAdminIndex 仅移除已发布的单管理员索引，拒绝同名的自定义约束。
func removeSingleAdminIndex(tx *gorm.DB, users *tableShape) error {
	model := &entity.User{}
	stmt := &gorm.Statement{DB: tx}
	if err := stmt.Parse(model); err != nil {
		return migrationError("解析账号来源结构", err)
	}
	source := *users
	source.indexes = maps.Clone(users.indexes)
	delete(source.indexes, singleAdminIndex)
	if err := source.check(tx, stmt.Schema); err != nil {
		return err
	}
	// GORM 的索引检查没有部分索引的谓词，仅在当前 schema 核对旧索引的列和条件。
	const query = `SELECT EXISTS (
		SELECT 1 FROM pg_index x
		JOIN pg_class i ON i.oid = x.indexrelid
		WHERE x.indrelid = 'pilas_users'::regclass AND i.relname = ?
		AND x.indisunique AND x.indisvalid AND x.indnatts = 1
		AND pg_get_indexdef(i.oid, 1, false) = 'role'
		AND pg_get_expr(x.indpred, x.indrelid) = '(role = ''platform_admin''::text)'
	)`
	var matches bool
	if err := tx.Raw(query, singleAdminIndex).Scan(&matches).Error; err != nil {
		return migrationError("核对单管理员索引", err)
	}
	if !matches {
		return incompatible("单管理员索引与已知结构不符")
	}
	if err := tx.Migrator().DropIndex(model, singleAdminIndex); err != nil {
		return migrationError("移除单管理员索引", err)
	}
	return nil
}

// addResumeOrigin 只升级已知的运行结构。终态回执保留原样，切换前须停止旧网关受理。
func addResumeOrigin(tx *gorm.DB, table *tableShape) error {
	model := &entity.WorkflowRun{}
	stmt := &gorm.Statement{DB: tx}
	if err := stmt.Parse(model); err != nil {
		return migrationError("解析续跑来源结构", err)
	}
	const index = "pilas_workflow_successor"
	fk := stmt.Schema.Relationships.Relations["Origin"].ParseConstraint()
	if fk == nil || table.constraints[fk.Name] != "" || table.indexes[index] {
		return incompatible("续跑来源约束冲突")
	}
	source := *table
	source.columns = maps.Clone(table.columns)
	source.columns["resume_id"] = columnShape{dataType: "text"}
	if _, ok := source.columns["center_batch"]; !ok {
		source.columns["center_batch"] = columnShape{dataType: "text"}
	}
	source.indexes = maps.Clone(table.indexes)
	source.indexes[index] = true
	source.constraints = maps.Clone(table.constraints)
	source.constraints[fk.Name] = "f"
	source.foreignKeys = maps.Clone(table.foreignKeys)
	source.foreignKeys[fk.Name] = foreignKeyShape{target: model.TableName(), columns: "workspace_id,resume_id", targetColumns: "workspace_id,id", onDelete: "RESTRICT"}
	if err := source.check(tx, stmt.Schema); err != nil {
		return err
	}
	for _, item := range []any{model, &entity.OperatorTask{}} {
		var active int64
		if err := tx.Model(item).Where("status IN ?", []string{"PENDING", "RUNNING"}).Count(&active).Error; err != nil {
			return migrationError("检查切换前在途任务", err)
		}
		if active > 0 {
			return incompatible("请等待在途任务收束后再升级工作流")
		}
	}
	m := tx.Migrator()
	if err := m.AddColumn(model, "ResumeID"); err != nil {
		return migrationError("新增续跑来源", err)
	}
	if err := m.CreateIndex(model, index); err != nil {
		return migrationError("新增续跑唯一约束", err)
	}
	if err := m.CreateConstraint(model, "Origin"); err != nil {
		return migrationError("新增续跑工作空间约束", err)
	}
	// 供后续任务中心增量检查复用，最终仍重新读取实际目录。
	if _, exists := table.columns["center_batch"]; !exists {
		delete(source.columns, "center_batch")
	}
	*table = source
	return nil
}
