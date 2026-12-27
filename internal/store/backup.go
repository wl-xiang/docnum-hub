package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Backup 通过 SQLite VACUUM INTO 生成一致性快照，校验完整性后原子改名。
func Backup(ctx context.Context, db *sql.DB, destDir, prefix string, keep int) (string, error) {
	if err := os.MkdirAll(destDir, 0o750); err != nil {
		return "", err
	}
	stamp := time.Now().UTC().Format("20060102T150405") + fmt.Sprintf("%03d", time.Now().UTC().Nanosecond()/1e6)
	base := fmt.Sprintf("%s-%s-%s.db", prefix, stamp, platformShortToken())
	finalPath := filepath.Join(destDir, base)
	tmpPath := finalPath + ".tmp"
	_ = os.Remove(tmpPath)

	conn, err := db.Conn(ctx)
	if err != nil {
		return "", err
	}
	escaped := strings.ReplaceAll(filepath.ToSlash(tmpPath), "'", "''")
	_, vacErr := conn.ExecContext(ctx, "VACUUM INTO '"+escaped+"'")
	conn.Close()
	if vacErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("VACUUM INTO 失败: %w", vacErr)
	}
	absTmp, _ := filepath.Abs(tmpPath)
	verifyDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(absTmp)+"?mode=ro&_pragma=query_only(1)")
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	var result string
	checkErr := verifyDB.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result)
	verifyDB.Close()
	if checkErr != nil || result != "ok" {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("备份完整性校验失败: %v (%s)", checkErr, result)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if keep > 0 {
		cleanupBackups(destDir, prefix, keep)
	}
	return finalPath, nil
}

func platformShortToken() string {
	return fmt.Sprintf("%x", time.Now().UnixNano()%0xffffff)
}

func cleanupBackups(dir, prefix string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path string
		mod  time.Time
	}
	var items []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix+"-") || !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		info, err := e.Info()
		if err == nil {
			items = append(items, item{filepath.Join(dir, e.Name()), info.ModTime()})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.After(items[j].mod) })
	for i := keep; i < len(items); i++ {
		_ = os.Remove(items[i].path)
	}
}
