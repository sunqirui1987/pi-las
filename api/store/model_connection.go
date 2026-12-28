// 本文件保存 OpenAI 兼容接口的唯一连接，凭证不进入目录、草稿或运行记录。
package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const modelCredentialDomain = "pi-las/model-connection/v1"

// ModelConnectionRepository 按共享工作空间保存加密模型连接。
type ModelConnectionRepository struct {
	database *Database
	cipher   cipher.AEAD
}

// NewModelConnectionRepository 使用网关提供的独立加密密钥，构造时不访问数据库。
func NewModelConnectionRepository(database *Database, key []byte) (*ModelConnectionRepository, error) {
	if len(key) != 32 {
		return nil, errors.New("模型连接凭证需要 32 字节加密密钥")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("无法初始化模型凭证加密")
	}
	crypt, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, errors.New("无法初始化模型凭证加密")
	}
	return &ModelConnectionRepository{database: database, cipher: crypt}, nil
}

// read 按工作台读取配置，区分首次配置与数据库故障。
func (r *ModelConnectionRepository) read(ctx context.Context, workspace string) (entity.ModelConnection, error) {
	var row entity.ModelConnection
	err := r.database.Session(ctx).Where("workspace_id = ?", workspace).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, nil
	}
	if err != nil {
		return row, databaseError("读取模型连接配置", err)
	}
	return row, nil
}

// credentialScope 将密文绑定到工作台与地址，换地址时不能复用原密钥。
func credentialScope(workspace, baseURL string) []byte {
	return []byte(modelCredentialDomain + "\n" + workspace + "\n" + baseURL)
}

// decrypt 只在服务器内解析凭证，不透传解密失败信息。
func (r *ModelConnectionRepository) decrypt(row entity.ModelConnection) ([]byte, error) {
	return r.cipher.Open(nil, nil, row.Credentials, credentialScope(row.WorkspaceID, row.BaseURL))
}

// Read 为管理员表单解密已保存的凭证；凭证不可读时允许重新填写。
func (r *ModelConnectionRepository) Read(ctx context.Context, workspace string) (modelconnection.Settings, error) {
	row, err := r.read(ctx, workspace)
	if err != nil {
		return modelconnection.Settings{}, err
	}
	result := modelconnection.Settings{BaseURL: row.BaseURL, DefaultModel: row.DefaultModel}
	if row.Revision == "" {
		return result, nil
	}
	key, keyErr := r.decrypt(row)
	if keyErr != nil {
		// 保留地址供管理员重新配置，并用当前请求编号关联解密故障。
		logging.FromContext(ctx).WarnContext(ctx, "model.settings_credentials_unreadable",
			"workspace_id", workspace, "operation", "load_credentials", "reason", "credentials_unreadable")
		return result, nil
	}
	result.APIKey = string(key)
	result.Configured = true
	return result, nil
}

// Save 原子替换连接；写入新密钥时轮换修订，使旧修订的测试结果失效。
func (r *ModelConnectionRepository) Save(ctx context.Context, workspace string, input modelconnection.Update) (modelconnection.Settings, error) {
	result := modelconnection.Settings{
		BaseURL:      input.BaseURL,
		APIKey:       input.APIKey,
		Configured:   true,
		DefaultModel: input.DefaultModel,
	}
	if input.APIKey == "" {
		current, err := r.read(ctx, workspace)
		if err != nil {
			return modelconnection.Settings{}, err
		}
		key, keyErr := r.decrypt(current)
		if keyErr != nil || current.BaseURL != input.BaseURL {
			return modelconnection.Settings{}, domain.Problem("INVALID_INPUT", "api_key", "请填写此接口的 API Key")
		}
		// 只更新预填偏好；若凭证在读取后轮换，管理员须重新加载设置。
		updated := r.database.Session(ctx).Model(&entity.ModelConnection{}).
			Where("workspace_id = ? AND revision = ?", workspace, current.Revision).
			Update("default_model", input.DefaultModel)
		if updated.Error != nil {
			return modelconnection.Settings{}, databaseError("保存示例模型 ID", updated.Error)
		}
		if updated.RowsAffected != 1 {
			return modelconnection.Settings{}, domain.Problem("CONFLICT", "model_connection", "模型连接已变更，请刷新后重试")
		}
		result.APIKey = string(key)
		return result, nil
	}
	row := entity.ModelConnection{
		WorkspaceID:  workspace,
		BaseURL:      input.BaseURL,
		DefaultModel: input.DefaultModel,
		Revision:     domain.ID("mc_"),
		Credentials:  r.cipher.Seal(nil, nil, []byte(input.APIKey), credentialScope(workspace, input.BaseURL)),
	}
	saved := r.database.Session(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"base_url", "credentials", "revision", "default_model"}),
	}).Create(&row)
	if saved.Error != nil {
		return modelconnection.Settings{}, databaseError("保存模型连接", saved.Error)
	}
	if saved.RowsAffected != 1 {
		return modelconnection.Settings{}, domain.Problem("CONFLICT", "model_connection", "模型连接未保存，请重试")
	}
	return result, nil
}

// Connection 在每次外发前读取固定修订；已轮换时拒绝使用新地址或密钥。
func (r *ModelConnectionRepository) Connection(ctx context.Context, workspace, revision string) (modelconnection.Connection, error) {
	row, err := r.read(ctx, workspace)
	if err != nil {
		return modelconnection.Connection{}, err
	}
	if revision == "" || revision != row.Revision {
		return modelconnection.Connection{}, modelconnection.Changed()
	}
	key, err := r.decrypt(row)
	if err != nil {
		return modelconnection.Connection{}, logging.Diagnose(modelconnection.Changed(), logging.Failure{
			Component: "model", Operation: "load_credentials", Reason: "credentials_unreadable",
		})
	}
	return modelconnection.Connection{BaseURL: row.BaseURL, APIKey: string(key)}, nil
}
