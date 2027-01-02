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
	if previous := tables["pilas_datasets"]; previous != nil && previous.columns["created_at"].dataType == "" {
		if err := addDatasetCreatedAt(tx); err != nil {
			return nil, err
		}
		// 后续录制来源升级还会对照当前实体校验登记表。
		previous.columns["created_at"] = columnShape{dataType: "timestamp with time zone"}
		previous.indexes["pilas_dataset_created"] = false
		steps = append(steps, "dataset_created_at")
	}
	// 只对完整的摘要表增加展示信息，不推测既有凭证的创建人。
	if previous := tables["pilas_client_tokens"]; previous != nil && previous.columns["secret_cipher"].dataType == "" {
		expected := map[string]columnShape{
			"id":           {dataType: "text", notNull: true},
			"workspace_id": {dataType: "text", notNull: true},
			"name":         {dataType: "character varying(80)", notNull: true},
			"digest":       {dataType: "character(64)", notNull: true},
			"created_at":   {dataType: "timestamp with time zone", notNull: true},
		}
		if !maps.Equal(previous.columns, expected) {
			return nil, incompatible("无法识别工作台 API Key 来源结构")
		}
		for _, field := range []string{"Owner", "SecretCipher"} {
			if err := tx.Migrator().AddColumn(&entity.ClientToken{}, field); err != nil {
				return nil, migrationError("增加工作台 API Key 密文与归属", err)
			}
		}
		steps = append(steps, "client_key_display")
	}
	// 旧凭证没有过期时间，保留历史关联，但不再参与展示、认证或后台授权。
	if previous := tables["pilas_client_tokens"]; previous != nil && previous.columns["expires_at"].dataType == "" {
		if err := tx.Migrator().AddColumn(&entity.ClientToken{}, "ExpiresAt"); err != nil {
			return nil, migrationError("增加客户 JWT 到期时间", err)
		}
		steps = append(steps, "client_jwt_expiry")
	}
	// 两张表必须同时缺失且已有完整转换结构。部分缺失交给最终检查拒绝。
	if tables["pilas_dataset_batches"] == nil && tables["pilas_dataset_partitions"] == nil && tables["pilas_conversion_tasks"] != nil && tables["pilas_dataset_versions"] != nil {
		if err := tx.Migrator().CreateTable(&entity.DatasetBatch{}, &entity.DatasetPartition{}); err != nil {
			return nil, migrationError("创建批次和分区检查点", err)
		}
		steps = append(steps, "dataset_partitions")
	}
	if parts := tables["pilas_capture_parts"]; parts != nil && parts.columns["payload"].dataType == "bytea" && tables["pilas_dataset_files"] != nil {
		if err := migrateCloudIndexes(tx, tables); err != nil {
			return nil, err
		}
		steps = append(steps, "cloud_file_indexes")
	}
	if users := tables["pilas_users"]; users != nil && users.indexes[singleAdminIndex] {
		if err := removeSingleAdminIndex(tx, users); err != nil {
			return nil, err
		}
		steps = append(steps, "allow_multiple_admins")
	}
	// 旧 Cookie 的摘要不转为 Bearer 凭证，升级时统一失效。
	if users := tables["pilas_users"]; users != nil && tables["pilas_auth_keys"] == nil {
		if users.columns["auth_key"] != (columnShape{dataType: "character(64)"}) ||
			users.columns["auth_expires_at"] != (columnShape{dataType: "timestamp with time zone"}) ||
			users.constraints["pilas_user_auth_pair"] != "c" || !users.indexes["idx_pilas_users_auth_key"] {
			return nil, incompatible("无法识别旧版账号登录凭证结构")
		}
		if err := tx.Migrator().CreateTable(&entity.AuthKey{}); err != nil {
			return nil, migrationError("创建独立登录凭证表", err)
		}
		if err := tx.Exec("ALTER TABLE pilas_users DROP COLUMN auth_key, DROP COLUMN auth_expires_at").Error; err != nil {
			return nil, migrationError("移除旧版单会话字段", err)
		}
		steps = append(steps, "account_auth_keys")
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
	// 只接受整组缺失的旧结构，部分缺失交给最终校验拒绝，其他结构漂移会回滚本次 DDL。
	recording := &entity.Capture{}
	part := &entity.CapturePart{}
	if tables[recording.TableName()] == nil && tables[part.TableName()] == nil && tables["pilas_users"] != nil {
		if err := tx.Migrator().CreateTable(recording, part); err != nil {
			return nil, migrationError("创建设备录制与分片表", err)
		}
		if err := upgradeRecordings(tx, tables["pilas_datasets"]); err != nil {
			return nil, err
		}
		steps = append(steps, "device_capture")
	} else if previous := tables[recording.TableName()]; previous != nil && tables[part.TableName()] != nil {
		// 专用凭证不得转换成工作台权限。保留每条录制和分片。
		if digest, ok := previous.columns["digest"]; ok {
			if digest != (columnShape{dataType: "text", notNull: true}) || !previous.indexes["pilas_capture_token"] || previous.columns["api_key_id"].dataType != "" {
				return nil, incompatible("无法识别采集授权结构")
			}
			if err := tx.Migrator().DropColumn(recording, "digest"); err != nil {
				return nil, migrationError("移除单次录制凭证", err)
			}
			delete(previous.columns, "digest")
			delete(previous.indexes, "pilas_capture_token")
			steps = append(steps, "remove_capture_digest")
		}
		if col, exists := previous.columns["api_key_id"]; exists {
			if col != (columnShape{dataType: "text"}) {
				return nil, incompatible("无法识别录制 Key 关联")
			}
			if err := tx.Migrator().DropColumn(recording, "api_key_id"); err != nil {
				return nil, migrationError("移除录制 Key 关联", err)
			}
			delete(previous.columns, "api_key_id")
			steps = append(steps, "remove_capture_key")
		}
		if _, exists := previous.columns["plan"]; !exists {
			if err := upgradeReceiver(tx, previous, tables["pilas_datasets"]); err != nil {
				return nil, err
			}
			steps = append(steps, "ros2_receiver")
		}
	}
	// 存量录制保留其已登记的原始格式。只有完整录制结构可新增派生文件。
	if tables["pilas_users"] != nil && tables["pilas_capture_files"] == nil {
		m := tx.Migrator()
		if !m.HasTable(recording) || !m.HasTable(part) || !m.HasConstraint(&entity.Dataset{}, "pilas_recording_format") {
			return nil, incompatible("缺少录制表或格式约束")
		}
		if err := m.CreateTable(&entity.CaptureFile{}); err != nil {
			return nil, migrationError("创建采集文件表", err)
		}
		if err := m.DropConstraint(&entity.Dataset{}, "pilas_recording_format"); err != nil {
			return nil, migrationError("移除原录制格式约束", err)
		}
		if err := m.CreateConstraint(&entity.Dataset{}, "pilas_recording_format"); err != nil {
			return nil, migrationError("允许采集生成 LeRobot", err)
		}
		steps = append(steps, "capture_lerobot_files")
	}
	// 来源明细成对引入。仅两张表均不存在且父表完整时允许升级，缺单表交给最终检查拒绝。
	inputs := &entity.WorkflowRunInput{}
	sources := &entity.DatasetVersionSource{}
	if tables[inputs.TableName()] == nil && tables[sources.TableName()] == nil && tables["pilas_users"] != nil {
		for _, parent := range []any{&entity.DatasetVersion{}, &entity.WorkflowRun{}} {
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
	// 只在已登记批次和分区的工作台增加独立计划表，其他表漂移由迁移末次检查回滚。
	if tables["pilas_training_plans"] == nil && tx.Migrator().HasTable(&entity.DatasetBatch{}) && tx.Migrator().HasTable(&entity.DatasetPartition{}) {
		if err := tx.Migrator().CreateTable(&entity.TrainingPlan{}); err != nil {
			return nil, migrationError("创建训练接入计划", err)
		}
		steps = append(steps, "training_plans")
	}
	if tables["pilas_depth_previews"] == nil && tx.Migrator().HasTable(&entity.OperatorTask{}) {
		if err := tx.Migrator().CreateTable(&entity.DepthPreview{}); err != nil {
			return nil, migrationError("创建深度可视化视频索引", err)
		}
		steps = append(steps, "depth_previews")
	}
	// 仅向具备来源索引与训练计划的结构添加历史引用，保留当前登记及所有已发布计划。
	if tables["pilas_dataset_label_revisions"] == nil && tx.Migrator().HasTable(&entity.DatasetVersion{}) &&
		tx.Migrator().HasTable(&entity.DatasetVersionSource{}) && tx.Migrator().HasTable(&entity.TrainingPlan{}) {
		if err := tx.Migrator().CreateTable(&entity.DatasetLabelRevision{}); err != nil {
			return nil, migrationError("创建历史标注索引", err)
		}
		steps = append(steps, "dataset_label_revisions")
	}
	// 历史版本使用专用凭证或 Key 编号。只移除已知授权字段，保留发布清单。
	if old := tables["pilas_training_plans"]; old != nil {
		_, digest := old.columns["access_digest"]
		_, expiry := old.columns["expires_at"]
		col, bound := old.columns["api_key_id"]
		var obsolete []string
		if digest || expiry {
			if bound || old.columns["access_digest"] != (columnShape{dataType: "character(64)"}) || old.columns["expires_at"] != (columnShape{dataType: "timestamp with time zone"}) {
				return nil, incompatible("无法识别发布授权结构")
			}
			obsolete = []string{"access_digest", "expires_at"}
		} else if bound {
			if col != (columnShape{dataType: "text"}) {
				return nil, incompatible("无法识别发布 Key 关联")
			}
			obsolete = []string{"api_key_id"}
		}
		for _, column := range obsolete {
			if err := tx.Migrator().DropColumn(&entity.TrainingPlan{}, column); err != nil {
				return nil, migrationError("移除发布授权字段", err)
			}
		}
		if len(obsolete) > 0 {
			steps = append(steps, "remove_training_key")
		}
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

// addDatasetCreatedAt 仅以同工作台的结算或登记回执还原历史时间，缺少依据的登记留空。
func addDatasetCreatedAt(tx *gorm.DB) error {
	model := &entity.Dataset{}
	if err := tx.Migrator().AddColumn(model, "CreatedAt"); err != nil {
		return migrationError("增加数据集创建时间", err)
	}
	// 旧版成功回执在登记事务内按固定的 24 小时窗口写入到期时间。
	if err := tx.Exec(`
		WITH events AS (
			SELECT workspace_id, result_id AS id, ended_at AS created_at
			FROM pilas_workflow_runs WHERE status = 'COMPLETED' AND result_id <> ''
			UNION ALL
			SELECT workspace_id, convert_from(response, 'UTF8')::jsonb->>'dataset_id', expires_at - interval '24 hours'
			FROM pilas_receipts WHERE operation IN ('dataset.import', 'capture.register')
		)
		UPDATE pilas_datasets AS d SET created_at = first_event.created_at
		FROM (SELECT workspace_id, id, min(created_at) AS created_at FROM events GROUP BY workspace_id, id) AS first_event
		WHERE d.workspace_id = first_event.workspace_id AND d.id = first_event.id`).Error; err != nil {
		return migrationError("恢复数据集登记时间", err)
	}
	if err := tx.Migrator().CreateIndex(model, "pilas_dataset_created"); err != nil {
		return migrationError("创建数据集时间索引", err)
	}
	return nil
}

// upgradeRecordings 仅升级带旧版具名约束且尚无设备引用的登记表，保留所有登记及目录。
func upgradeRecordings(tx *gorm.DB, table *tableShape) error {
	if table == nil || table.constraints["pilas_dataset_format"] != "c" || table.constraints["pilas_dataset_binding_state"] != "c" {
		return incompatible("数据集来源约束不符合已发布结构")
	}
	if _, exists := table.columns["recording_id"]; exists {
		return incompatible("数据集录制引用结构不完整")
	}
	model := &entity.Dataset{}
	m := tx.Migrator()
	for _, column := range []string{"RecordingID", "Device", "RecordedAt", "DurationNS"} {
		if err := m.AddColumn(model, column); err != nil {
			return migrationError("增加录制来源信息", err)
		}
	}
	for _, name := range []string{"pilas_dataset_format", "pilas_dataset_binding_state"} {
		if err := m.DropConstraint(model, name); err != nil {
			return migrationError("替换原有单格式约束", err)
		}
	}
	for _, name := range []string{"Recording", "pilas_recording_binding", "pilas_recording_format"} {
		if err := m.CreateConstraint(model, name); err != nil {
			return migrationError("创建录制来源约束", err)
		}
	}
	if err := m.CreateIndex(model, "pilas_recording_link"); err != nil {
		return migrationError("创建原件引用索引", err)
	}
	return nil
}

// upgradeReceiver 仅升级已支持设备上传、但未引入订阅与录制时间的完整来源结构。
func upgradeReceiver(tx *gorm.DB, recordings, datasets *tableShape) error {
	if datasets == nil {
		return incompatible("缺少数据集登记表")
	}
	changes := []struct {
		model      any
		source     *tableShape
		columns    []string
		constraint string
	}{
		{
			model:      &entity.Capture{},
			source:     recordings,
			columns:    []string{"Device", "StartedAt", "DurationNS", "Plan", "Failure", "LeaseUntil"},
			constraint: "pilas_capture_state",
		},
		{
			model:      &entity.Dataset{},
			source:     datasets,
			columns:    []string{"Device", "RecordedAt", "DurationNS"},
			constraint: "pilas_recording_format",
		},
	}
	for _, change := range changes {
		stmt := &gorm.Statement{DB: tx}
		if err := stmt.Parse(change.model); err != nil {
			return migrationError("解析录制来源结构", err)
		}
		// 只在内存副本补齐预期差异，任何部分升级或额外列都拒绝写入。
		source := *change.source
		source.columns = maps.Clone(source.columns)
		source.constraints = maps.Clone(source.constraints)
		for _, name := range change.columns {
			field := stmt.Schema.FieldsByName[name]
			if _, exists := source.columns[field.DBName]; exists {
				return incompatible("录制来源信息已部分存在")
			}
			source.columns[field.DBName] = columnShape{
				dataType: postgresType(tx.Dialector.DataTypeOf(field)),
				notNull:  field.NotNull,
			}
		}
		if change.source == recordings {
			if _, exists := source.constraints["pilas_capture_duration"]; exists {
				return incompatible("录制时长约束已存在")
			}
			source.constraints["pilas_capture_duration"] = "c"
		}
		if err := source.check(tx, stmt.Schema); err != nil {
			return err
		}
	}
	m := tx.Migrator()
	for _, change := range changes {
		for _, column := range change.columns {
			if err := m.AddColumn(change.model, column); err != nil {
				return migrationError("增加订阅计划与录制信息", err)
			}
		}
		if err := m.DropConstraint(change.model, change.constraint); err != nil {
			return migrationError("移除旧录制约束", err)
		}
		if err := m.CreateConstraint(change.model, change.constraint); err != nil {
			return migrationError("更新录制约束", err)
		}
	}
	if err := m.CreateConstraint(&entity.Capture{}, "pilas_capture_duration"); err != nil {
		return migrationError("新增录制时长约束", err)
	}
	return nil
}

// migrateCloudIndexes 只接受三张空的原文件表。已有正文不能在迁移事务中外发，直接拒绝并保留。
func migrateCloudIndexes(tx *gorm.DB, tables map[string]*tableShape) error {
	changes := []struct {
		model    any
		body     string
		oldCheck string
	}{
		{&entity.CapturePart{}, "payload", ""},
		{&entity.CaptureFile{}, "body", "pilas_capture_file_size"},
		{&entity.DatasetFile{}, "body", "pilas_file_size"},
	}
	if tables["pilas_capture_files"] == nil {
		return incompatible("缺少采集文件表")
	}
	// GORM 行锁无法锁住空表。只锁本次变更的三张表，禁止检查与 DDL 之间插入正文。
	if err := tx.Exec("LOCK TABLE pilas_capture_parts, pilas_capture_files, pilas_dataset_files IN ACCESS EXCLUSIVE MODE").Error; err != nil {
		return migrationError("锁定文件索引", err)
	}
	m := tx.Migrator()
	for _, change := range changes {
		stmt := &gorm.Statement{DB: tx}
		if err := stmt.Parse(change.model); err != nil {
			return migrationError("读取文件索引模型", err)
		}
		source := tables[stmt.Schema.Table]
		if source.columns[change.body] != (columnShape{dataType: "bytea", notNull: true}) {
			return incompatible("文件表来源字段不匹配")
		}
		var count int64
		if err := tx.Model(change.model).Count(&count).Error; err != nil {
			return migrationError("确认文件表为空", err)
		}
		if count != 0 {
			return incompatible("存在未转存的文件，禁止移除正文列")
		}
		columns := []string{"ConnectionID", "Bucket", "Prefix", "ObjectKey"}
		if change.oldCheck == "" {
			columns = append(columns, "Size")
		} else if source.constraints[change.oldCheck] != "c" {
			return incompatible("原始文件长度约束缺失")
		}
		for _, field := range columns {
			if err := m.AddColumn(change.model, field); err != nil {
				return migrationError("添加云端引用列", err)
			}
		}
		if err := m.DropColumn(change.model, change.body); err != nil {
			return migrationError("移除空表正文列", err)
		}
		for name, check := range stmt.Schema.ParseCheckConstraints() {
			if check.Field == nil || (check.Field.Name != "Size" && check.Field.Name != "Digest") {
				continue
			}
			if err := m.CreateConstraint(change.model, name); err != nil {
				return migrationError("设置文件索引约束", err)
			}
		}
	}
	return nil
}
