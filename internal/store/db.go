package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"docnumhub/internal/config"
)

type DB struct {
	*sql.DB
	Cfg      config.Config
	writeSem chan struct{}
}

func sqliteDSN(dbPath string, busyMS int, readOnly bool) string {
	abs, _ := filepath.Abs(dbPath)
	slashPath := filepath.ToSlash(abs)
	if len(slashPath) >= 2 && slashPath[1] == ':' {
		slashPath = "/" + slashPath
	}
	u := &url.URL{Scheme: "file", Path: slashPath}
	q := u.Query()
	if readOnly {
		q.Set("mode", "ro")
	} else {
		q.Set("mode", "rwc")
	}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyMS))
	u.RawQuery = q.Encode()
	return u.String()
}

func Open(cfg config.Config) (*DB, error) {
	return OpenPath(filepath.Join(cfg.DataDir, "Database", "docnumhub.db"), cfg)
}

func OpenPath(dbPath string, cfg config.Config) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		return nil, err
	}
	sqlDB, err := sql.Open("sqlite", sqliteDSN(dbPath, cfg.DBBusyTimeoutMS, false))
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(cfg.DBMaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.DBMaxOpenConns / 2)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("连接 SQLite 失败: %w", err)
	}
	var journalMode, fk, busy int
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(new(string)); err != nil {
		sqlDB.Close()
		return nil, err
	}
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		sqlDB.Close()
		return nil, err
	}
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
		sqlDB.Close()
		return nil, err
	}
	_ = journalMode
	if fk != 1 {
		sqlDB.Close()
		return nil, fmt.Errorf("SQLite foreign_keys 未启用")
	}
	wrapped := &DB{DB: sqlDB, Cfg: cfg, writeSem: make(chan struct{}, 1)}
	return wrapped, nil
}

func (d *DB) WithWriteTx(ctx context.Context, fn func(context.Context, *sql.Conn) error) error {
	queueMS := d.Cfg.WriteQueueTimeoutMS
	if queueMS <= 0 {
		queueMS = 10000
	}
	queueCtx, cancelQueue := context.WithTimeout(ctx, time.Duration(queueMS)*time.Millisecond)
	defer cancelQueue()
	select {
	case d.writeSem <- struct{}{}:
		defer func() { <-d.writeSem }()
	case <-queueCtx.Done():
		return &QueueTimeoutError{Cause: queueCtx.Err()}
	}

	txMS := d.Cfg.TxTimeoutMS
	if txMS <= 0 {
		txMS = 5000
	}
	txCtx, cancelTx := context.WithTimeout(ctx, time.Duration(txMS)*time.Millisecond)
	defer cancelTx()

	conn, err := d.DB.Conn(txCtx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(txCtx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			rctx, rcancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer rcancel()
			_, _ = conn.ExecContext(rctx, "ROLLBACK")
		}
	}()

	if err := fn(txCtx, conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(txCtx, "COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}

type QueueTimeoutError struct{ Cause error }

func (e *QueueTimeoutError) Error() string { return "数据库写入排队超时: " + e.Cause.Error() }
func (e *QueueTimeoutError) Unwrap() error { return e.Cause }
