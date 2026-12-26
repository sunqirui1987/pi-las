package store

// 本仓储只保存单套平台凭证；管理接口不会返回密文或明文。
import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/assistant"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const assistantSettingsID = "platform"
const assistantCredentialDomain = "pi-las/assistant/platform/v1"

// AssistantSettingsRepository 持久化全平台连接，使用与 Kodo 独立的密钥。
type AssistantSettingsRepository struct {
	db     *gorm.DB
	cipher cipher.AEAD
}

// NewAssistantSettingsRepository 要求网关提供持久化密钥，不支持无加密配置。
func NewAssistantSettingsRepository(db *gorm.DB, key []byte) (*AssistantSettingsRepository, error) {
	repository := &AssistantSettingsRepository{db: db}
	if len(key) != 32 {
		return nil, errors.New("AI智能体凭证需要 32 字节加密密钥")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("无法初始化AI智能体凭证加密")
	}
	repository.cipher, err = cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, errors.New("无法初始化AI智能体凭证加密")
	}
	return repository, nil
}

// Settings 查询脱敏状态；仅检查本机密钥是否还能解密已保存凭证。
func (r *AssistantSettingsRepository) Settings(ctx context.Context) (assistant.Settings, error) {
	var row entity.AssistantSettings
	err := r.db.WithContext(ctx).Where("id = ?", assistantSettingsID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return settingsView(row, false), nil
	}
	if err != nil {
		return assistant.Settings{}, databaseError("读取AI智能体设置", err)
	}
	_, keyErr := r.cipher.Open(nil, nil, row.Credentials, []byte(assistantCredentialDomain))
	return settingsView(row, keyErr == nil), nil
}

// SaveSettings 原子替换连接；未填写密钥时只允许在原点不变的情况下保留旧密钥。
func (r *AssistantSettingsRepository) SaveSettings(ctx context.Context, input assistant.SettingsInput) (assistant.Settings, error) {
	row := entity.AssistantSettings{
		ID:       assistantSettingsID,
		Revision: domain.ID("agt_"),
		BaseURL:  input.BaseURL,
		Version:  1,
	}
	db := r.db.WithContext(ctx)
	if input.APIKey == "" {
		return r.keepCredential(db, row)
	}
	row.Credentials = r.cipher.Seal(nil, nil, []byte(input.APIKey), []byte(assistantCredentialDomain))
	// 旧助手仅在原区域继续可用；原点变更和清除旧绑定必须原子提交。
	sameOrigin := "pilas_assistant_settings.base_url = EXCLUDED.base_url"
	updates := clause.Assignments(map[string]any{
		"revision": row.Revision, "base_url": row.BaseURL, "credentials": row.Credentials,
		"agent_id":       gorm.Expr("CASE WHEN " + sameOrigin + " THEN pilas_assistant_settings.agent_id ELSE '' END"),
		"environment_id": gorm.Expr("CASE WHEN " + sameOrigin + " THEN pilas_assistant_settings.environment_id ELSE '' END"),
		"version":        gorm.Expr("CASE WHEN " + sameOrigin + " THEN pilas_assistant_settings.version ELSE 1 END"),
	})
	result := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: updates,
	}).Create(&row)
	if result.Error != nil {
		return assistant.Settings{}, databaseError("保存AI智能体设置", result.Error)
	}
	if result.RowsAffected != 1 {
		return assistant.Settings{}, domain.Problem("CONFLICT", "agent", "AI智能体设置已变化，请重试")
	}
	return settingsView(row, true), nil
}

// keepCredential 按同一区域读取现有凭证；没有新字段可写，不覆盖并发轮换。
func (r *AssistantSettingsRepository) keepCredential(db *gorm.DB, next entity.AssistantSettings) (assistant.Settings, error) {
	var row entity.AssistantSettings
	err := db.Where("id = ? AND base_url = ?", next.ID, next.BaseURL).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return assistant.Settings{}, agentCredentialRequired()
	}
	if err != nil {
		return assistant.Settings{}, databaseError("读取AI智能体设置", err)
	}
	if _, err := r.cipher.Open(nil, nil, row.Credentials, []byte(assistantCredentialDomain)); err != nil {
		return assistant.Settings{}, agentCredentialRequired()
	}
	return settingsView(row, true), nil
}

// agentCredentialRequired 只提示重新输入凭证，不暴露解密或存储细节。
func agentCredentialRequired() error {
	return domain.Problem("INVALID_INPUT", "api_key", "请填写当前区域的 AGENTAPI_API_KEY")
}

// Connection 仅供服务器转发请求；缺配置或解密失败都不会发出外部请求。
func (r *AssistantSettingsRepository) Connection(ctx context.Context) (assistant.Connection, error) {
	var row entity.AssistantSettings
	err := r.db.WithContext(ctx).Where("id = ?", assistantSettingsID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return assistant.Connection{}, assistant.Unavailable()
	}
	if err != nil {
		return assistant.Connection{}, databaseError("读取AI智能体连接", err)
	}
	key, err := r.cipher.Open(nil, nil, row.Credentials, []byte(assistantCredentialDomain))
	if err != nil {
		return assistant.Connection{}, assistant.Unavailable()
	}
	return assistant.Connection{Settings: settingsView(row, true), APIKey: string(key), Revision: row.Revision}, nil
}

// settingsView 只投影可编辑字段及脱敏状态，不把内部助手绑定下发。
func settingsView(row entity.AssistantSettings, keyReadable bool) assistant.Settings {
	return assistant.Settings{
		Ready:         keyReadable && row.AgentID != "" && row.EnvironmentID != "",
		Configured:    keyReadable,
		BaseURL:       row.BaseURL,
		AgentID:       row.AgentID,
		Version:       row.Version,
		EnvironmentID: row.EnvironmentID,
	}
}
