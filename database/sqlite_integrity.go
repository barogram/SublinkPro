package database

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// CheckSQLiteIntegrity opens a standalone SQLite snapshot read-write with the
// shared driver and runs PRAGMA quick_check. Callers must close any other
// handle and should only pass validated temporary or restored files.
func CheckSQLiteIntegrity(ctx context.Context, path string) error {
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return fmt.Errorf("打开 SQLite 数据库失败: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("获取 SQLite 连接失败: %w", err)
	}
	defer func() { _ = sqlDB.Close() }()
	sqlDB.SetMaxOpenConns(1)

	rows, err := sqlDB.QueryContext(ctx, "PRAGMA quick_check")
	if err != nil {
		return fmt.Errorf("执行 SQLite 完整性检查失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	results := make([]string, 0, 1)
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return fmt.Errorf("读取 SQLite 完整性检查结果失败: %w", err)
		}
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("读取 SQLite 完整性检查结果失败: %w", err)
	}
	if len(results) == 0 {
		return errors.New("SQLite 完整性检查未返回结果")
	}
	for _, result := range results {
		if !strings.EqualFold(strings.TrimSpace(result), "ok") {
			return fmt.Errorf("SQLite 完整性检查失败: %s", result)
		}
	}
	return nil
}
