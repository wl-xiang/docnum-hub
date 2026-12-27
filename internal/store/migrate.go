package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"docnumhub/migrations"
)

func EnsureMigrationTable(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
  version INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  checksum TEXT NOT NULL,
  applied_at INTEGER NOT NULL,
  duration_ms INTEGER NOT NULL
)`)
	return err
}

func CurrentVersion(ctx context.Context, db *sql.DB) (int, error) {
	if err := EnsureMigrationTable(ctx, db); err != nil {
		return 0, err
	}
	var v int
	err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&v)
	return v, err
}

type migrationFile struct {
	version  int
	name     string
	body     string
	checksum string
}

func loadMigrationFiles() ([]migrationFile, error) {
	entries, err := migrations.Files.ReadDir(".")
	if err != nil {
		return nil, err
	}
	var out []migrationFile
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		parts := strings.SplitN(name, "_", 2)
		v, err := strconv.Atoi(parts[0])
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("非法迁移文件名 %s", name)
		}
		b, err := migrations.Files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		out = append(out, migrationFile{version: v, name: name, body: string(b), checksum: hex.EncodeToString(sum[:])})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

func Migrate(ctx context.Context, db *sql.DB, backupDir string) (int, error) {
	if err := EnsureMigrationTable(ctx, db); err != nil {
		return 0, err
	}
	files, err := loadMigrationFiles()
	if err != nil {
		return 0, err
	}
	rows, err := db.QueryContext(ctx, "SELECT version, checksum FROM schema_migrations")
	if err != nil {
		return 0, err
	}
	applied := map[int]string{}
	for rows.Next() {
		var v int
		var sum string
		if err := rows.Scan(&v, &sum); err != nil {
			rows.Close()
			return 0, err
		}
		applied[v] = sum
	}
	rows.Close()

	var pending []migrationFile
	for _, f := range files {
		if sum, ok := applied[f.version]; ok {
			if sum != f.checksum {
				return 0, fmt.Errorf("已应用迁移 %s 的校验和发生变化，拒绝启动", f.name)
			}
			continue
		}
		pending = append(pending, f)
	}
	if len(pending) == 0 {
		return CurrentVersion(ctx, db)
	}
	if strings.TrimSpace(backupDir) != "" {
		// 全新空库不需要生成空备份；已有表时先做在线一致性备份。
		var tableCount int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT IN ('schema_migrations')").Scan(&tableCount); err != nil {
			return 0, err
		}
		if tableCount > 0 {
			ver := pending[0].version - 1
			if _, err := Backup(ctx, db, backupDir, fmt.Sprintf("pre-migrate-v%04d", ver), 10); err != nil {
				return 0, fmt.Errorf("迁移前备份失败，已中止升级: %w", err)
			}
		}
	}

	for _, f := range pending {
		start := time.Now()
		conn, err := db.Conn(ctx)
		if err != nil {
			return 0, err
		}
		if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			conn.Close()
			return 0, err
		}
		ok := false
		if _, err = conn.ExecContext(ctx, f.body); err == nil {
			_, err = conn.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, checksum, applied_at, duration_ms) VALUES (?, ?, ?, ?, ?)", f.version, f.name, f.checksum, time.Now().UnixMilli(), time.Since(start).Milliseconds())
		}
		if err == nil {
			_, err = conn.ExecContext(ctx, "COMMIT")
			ok = err == nil
		}
		if !ok {
			rctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, _ = conn.ExecContext(rctx, "ROLLBACK")
			cancel()
			conn.Close()
			return 0, fmt.Errorf("执行迁移 %s 失败（已回滚，升级前备份已保留）: %w", f.name, err)
		}
		conn.Close()
	}
	return CurrentVersion(ctx, db)
}
