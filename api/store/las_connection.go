// 本文件按工作台加密保存 LAS 连接，连接替换和执行检查点通过行锁互斥。
package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const lasRevisionPrefix = "las_"

// LASConnectionRepository 只使用网关提供的独立加密材料。
type LASConnectionRepository struct {
	database *Database
	cipher   cipher.AEAD
}

// NewLASConnectionRepository 构造带随机 nonce 的凭证加密器。
func NewLASConnectionRepository(database *Database, key []byte) (*LASConnectionRepository, error) {
	if len(key) != 32 {
		return nil, errors.New("火山数据湖需要 32 字节加密密钥")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	crypt, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &LASConnectionRepository{database: database, cipher: crypt}, nil
}

// lasScope 将密文绑定至工作台、执行修订和密文标识，拒绝跨行替换。
func lasScope(row entity.LASConnection) []byte {
	return []byte("pi-las/las/v1\n" + row.WorkspaceID + "\n" + row.Revision + "\n" + row.SealID)
}

// read 可在配置写事务中锁定原行，确保比对密钥与更新修订使用同一份当前记录。
func (r *LASConnectionRepository) read(ctx context.Context, workspace string, lock bool) (entity.LASConnection, las.Credentials, error) {
	var row entity.LASConnection
	var keys las.Credentials
	query := r.database.Session(ctx).Where("workspace_id = ?", workspace)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, keys, nil
	}
	if err != nil {
		return row, keys, databaseError("读取火山数据湖连接", err)
	}
	plain, err := r.cipher.Open(nil, nil, row.Credentials, lasScope(row))
	if err != nil || json.Unmarshal(plain, &keys) != nil || keys.APIKey == "" {
		logging.FromContext(ctx).WarnContext(ctx, "las.settings_credentials_unreadable", "workspace_id", workspace, "operation", "load_credentials", "reason", "credentials_unreadable")
		return row, las.Credentials{}, nil
	}
	return row, keys, nil
}

// Read 为管理员配置页回填已解密的密钥，损坏的凭证允许重新填写。
func (r *LASConnectionRepository) Read(ctx context.Context, workspace string) (las.Settings, error) {
	_, keys, err := r.read(ctx, workspace, false)
	return las.Settings{Configured: keys.APIKey != "", APIKey: keys.APIKey}, err
}

// Save 只在提交成功后回填密钥，同值提交不轮换修订。首次配置竞争只接受先提交的写入。
func (r *LASConnectionRepository) Save(ctx context.Context, workspace string, input las.Credentials) (las.Settings, error) {
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		row, old, err := r.read(tx, workspace, true)
		if err != nil {
			return err
		}
		if input == old {
			return nil
		}
		previous := row.Revision
		row.Revision = domain.ID(lasRevisionPrefix)
		row.SealID = domain.ID("seal_")
		row.WorkspaceID = workspace
		plain, err := json.Marshal(input)
		if err != nil {
			return err
		}
		row.Credentials = r.cipher.Seal(nil, nil, plain, lasScope(row))
		db := r.database.Session(tx)
		var result *gorm.DB
		if previous == "" {
			result = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		} else {
			result = db.Model(&entity.LASConnection{}).Where("workspace_id = ? AND revision = ?", workspace, previous).
				Select("credentials", "revision", "SealID").Updates(&row)
		}
		if result.Error != nil {
			return databaseError("保存火山数据湖连接", result.Error)
		}
		if result.RowsAffected != 1 {
			return domain.Problem("CONFLICT", "las_connection", "配置已变化，请刷新后重试")
		}
		return nil
	})
	if err != nil {
		return las.Settings{}, err
	}
	return las.Settings{Configured: true, APIKey: input.APIKey}, nil
}

// Connection 续查与提交均按原修订读取。
func (r *LASConnectionRepository) Connection(ctx context.Context, workspace, revision string) (las.Credentials, error) {
	row, keys, err := r.read(ctx, workspace, false)
	if err != nil {
		return las.Credentials{}, err
	}
	if keys.APIKey == "" || revision == "" || revision != row.Revision {
		return las.Credentials{}, las.Changed()
	}
	return keys, nil
}
