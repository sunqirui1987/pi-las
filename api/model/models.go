// Package model 初始化 PostgreSQL 连接，不隐式迁移业务结构。
package model

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/logging"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// InitDB 用调用方的上下文检查连接；成功后由入口负责关闭底层连接池。
func InitDB(ctx context.Context, dsn string) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, logging.Diagnose(errors.New("PostgreSQL 连接配置无效"), logging.Failure{
			Component: "postgres", Operation: "open_pool", Reason: "invalid_configuration",
		})
	}
	pool, err := db.DB()
	if err != nil {
		return nil, errors.New("无法获取 PostgreSQL 连接池")
	}
	if err := pool.PingContext(ctx); err != nil {
		return nil, errors.Join(logging.DatabaseError("检查 PostgreSQL 连接", err), CloseDB(db))
	}
	return db, nil
}

// CloseDB 关闭共享连接池，不返回可能含连接参数的驱动诊断。
func CloseDB(db *gorm.DB) error {
	pool, err := db.DB()
	if err != nil {
		return errors.New("无法获取待关闭的 PostgreSQL 连接池")
	}
	if err := pool.Close(); err != nil {
		return errors.New("关闭 PostgreSQL 连接池失败")
	}
	return nil
}
