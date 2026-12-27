package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"docnumhub/internal/api"
	"docnumhub/internal/auth"
	"docnumhub/internal/bootstrap"
	"docnumhub/internal/config"
	"docnumhub/internal/exporter"
	"docnumhub/internal/platform"
	"docnumhub/internal/store"
	"docnumhub/internal/syslock"
	"golang.org/x/term"
)

var (
	version   = "0.1.0-dev"
	gitCommit = "unknown"
	buildTime = "unknown"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "init-admin":
			return runInitAdmin(args[1:])
		case "backup":
			return runBackupCLI(args[1:])
		case "version":
			data, _ := json.MarshalIndent(api.BuildInfo{Version: version, Commit: gitCommit, BuildTime: buildTime}, "", "  ")
			fmt.Println(string(data))
			return nil
		case "help", "-h", "--help":
			printUsage()
			return nil
		default:
			return fmt.Errorf("未知子命令 %s（可用：init-admin、backup、version）", args[0])
		}
	}
	return runServer(args)
}

func printUsage() {
	fmt.Println(`docnumhub - 政府公文文号分发平台

用法：
  docnumhub [flags]                         启动服务（首次自动生成 config.json、随机密钥与默认超管 admin/admin@1234）
  docnumhub init-admin [flags]              初始化或重置超级管理员
  docnumhub backup [--config path]          手动执行一次 SQLite 在线一致性备份
  docnumhub version                         查看版本信息

常用启动参数：
  --config <path>       配置文件路径（默认：可执行文件同级 config.json）
  --listen <addr>       监听地址，默认 127.0.0.1:8080
  --data-dir <dir>      数据目录
  --jwt-ttl <分钟>      JWT 有效期（10–120，默认 30）
  --bcrypt-cost <10-14> bcrypt 代价因子（默认 12）

init-admin 参数：
  --config <path>       配置文件路径
  --data-dir <dir>      数据目录（如使用独立部署目录）
  --username <name>     管理员登录名，默认 admin
  --display-name <名>   显示姓名，默认“超级管理员”
  --password <pwd>      初始密码（10–72 字节，含字母+数字或符号）；不传则终端交互输入`)
}

func runServer(args []string) error {
	cfg, err := config.Load(args)
	if err != nil {
		return fmt.Errorf("加载配置失败: %w", err)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	db, err := store.Open(cfg)
	if err != nil {
		return err
	}
	defer db.Close()

	locker, err := syslock.Acquire(filepath.Join(cfg.DataDir, "process.lock"))
	if err != nil {
		return fmt.Errorf("获取进程单实例锁失败（数据目录可能已被其他实例占用）: %w", err)
	}
	defer locker.Close()

	versionNum, err := store.CurrentVersion(context.Background(), db.DB)
	if err != nil {
		return err
	}
	if versionNum == 0 || cfg.AutoMigrate {
		migratedTo, mErr := store.Migrate(context.Background(), db.DB, cfg.BackupDir)
		if mErr != nil {
			return fmt.Errorf("数据库迁移失败: %w", mErr)
		}
		logger.Info("数据库迁移检查完成", "previous_version", versionNum, "current_version", migratedTo)
	} else if _, mErr := store.Migrate(context.Background(), db.DB, ""); mErr != nil {
		return fmt.Errorf("数据库版本校验失败（请确认 auto_migrate 或先手动迁移）: %w", mErr)
	}

	if seeded, adminName, sErr := bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg); sErr != nil {
		return fmt.Errorf("初始化默认超级管理员失败: %w", sErr)
	} else if seeded {
		logger.Warn("已创建默认超级管理员账号，首次登录须修改初始密码", "username", adminName)
	}

	exp := exporter.NewManager(db.DB, cfg)
	if err := exp.Start(context.Background()); err != nil {
		return fmt.Errorf("启动导出调度失败: %w", err)
	}
	defer exp.Stop(context.Background())

	srv := &http.Server{
		Addr: cfg.ListenAddr, Handler: api.NewServer(cfg, db, exp, api.BuildInfo{Version: version, Commit: gitCommit, BuildTime: buildTime}).Handler(),
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("服务已启动", "listen", cfg.ListenAddr, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case err := <-errCh:
		return err
	case sig := <-sigCh:
		logger.Info("收到停机信号，开始优雅停机", "signal", sig.String())
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP 优雅停机超时", "error", err)
		_ = srv.Close()
	}
	exp.Stop(shutdownCtx)
	logger.Info("服务已安全停止")
	return nil
}

func resolveInitConfig(configPath, dataDir string) (config.Config, error) {
	args := []string{}
	if configPath != "" {
		args = append(args, "--config", configPath)
	}
	if dataDir != "" {
		args = append(args, "--data-dir", dataDir)
	}
	return config.Load(args)
}

func runInitAdmin(args []string) error {
	fs := flag.NewFlagSet("init-admin", flag.ContinueOnError)
	configPath := fs.String("config", "", "配置文件路径")
	dataDir := fs.String("data-dir", "", "数据目录")
	username := fs.String("username", "admin", "登录名")
	displayName := fs.String("display-name", "超级管理员", "显示姓名")
	password := fs.String("password", "", "初始密码（留空交互输入）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := resolveInitConfig(*configPath, *dataDir)
	if err != nil {
		return err
	}
	*username = strings.TrimSpace(*username)
	if len(*username) < 3 || len(*username) > 64 {
		return errors.New("管理员登录名长度须为 3–64 位")
	}
	mustChange := 0
	pw := *password
	if pw == "" {
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Printf("请输入管理员密码（10–72 字节，含字母+数字或符号，输入不回显）：")
			b1, rErr := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if rErr != nil {
				return rErr
			}
			fmt.Printf("请再次输入密码确认：")
			b2, rErr := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if rErr != nil {
				return rErr
			}
			if string(b1) != string(b2) {
				return errors.New("两次输入的密码不一致")
			}
			pw = string(b1)
		} else {
			generated, gErr := platform.RandomPassword(16)
			if gErr != nil {
				return gErr
			}
			pw = generated
			mustChange = 1
		}
	}
	if err := platform.ValidatePassword(pw); err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw, cfg.BcryptCost)
	if err != nil {
		return err
	}
	db, err := store.Open(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := store.Migrate(context.Background(), db.DB, cfg.BackupDir); err != nil {
		return fmt.Errorf("迁移数据库失败: %w", err)
	}
	now := platform.NowMillis()
	var savedID string
	created := false
	err = db.WithWriteTx(context.Background(), func(ctx context.Context, conn *sql.Conn) error {
		var existingID string
		qErr := conn.QueryRowContext(ctx, "SELECT id FROM users WHERE username=?", *username).Scan(&existingID)
		if qErr == sql.ErrNoRows {
			savedID = platform.UUID()
			created = true
			if _, err := conn.ExecContext(ctx, `INSERT INTO users(id, username, password_hash, display_name, status, must_change_password, token_version, created_at, updated_at)
VALUES (?, ?, ?, ?, 'active', ?, 1, ?, ?)`, savedID, *username, hash, *displayName, mustChange, now, now); err != nil {
				return err
			}
		} else if qErr != nil {
			return qErr
		} else {
			savedID = existingID
			if _, err := conn.ExecContext(ctx, `UPDATE users SET password_hash=?, display_name=?, status='active', must_change_password=?, token_version=token_version+1, updated_at=? WHERE id=?`,
				hash, *displayName, mustChange, now, savedID); err != nil {
				return err
			}
		}
		_, err := conn.ExecContext(ctx, "INSERT INTO system_roles(user_id, role) VALUES (?, 'super_admin') ON CONFLICT(user_id, role) DO NOTHING", savedID)
		return err
	})
	if err != nil {
		return fmt.Errorf("写入超级管理员失败: %w", err)
	}
	if created {
		fmt.Printf("超级管理员创建成功：登录名=%s，用户ID=%s\n", *username, savedID)
	} else {
		fmt.Printf("超级管理员密码已重置：登录名=%s，用户ID=%s（旧登录态已失效）\n", *username, savedID)
	}
	if mustChange == 1 {
		fmt.Printf("一次性初始密码（请立即保存，首次登录须修改）：%s\n", pw)
	}
	return nil
}

func runBackupCLI(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	configPath := fs.String("config", "", "配置文件路径")
	dataDir := fs.String("data-dir", "", "数据目录")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := resolveInitConfig(*configPath, *dataDir)
	if err != nil {
		return err
	}
	db, err := store.Open(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	backupPath, err := store.Backup(context.Background(), db.DB, cfg.BackupDir, "manual-", 30)
	if err != nil {
		return fmt.Errorf("在线备份失败: %w", err)
	}
	fmt.Printf("备份完成（已通过 integrity_check）：%s\n", backupPath)
	return nil
}
