package main

import (
	"context"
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
	"docnumhub/internal/bootstrap"
	"docnumhub/internal/config"
	"docnumhub/internal/exporter"
	"docnumhub/internal/logging"
	"docnumhub/internal/store"
	"docnumhub/internal/syslock"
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
			return fmt.Errorf("未知子命令 %s（可用：backup、version）", args[0])
		}
	}
	return runServer(args)
}

func printUsage() {
	fmt.Println(`docnumhub - 政府公文文号分发平台

用法：
  docnumhub [flags]                         启动服务（首次自动生成 config.json 与随机密钥；内置管理员 admin/admin@1234）
  docnumhub backup [--config path]          手动执行一次 SQLite 在线一致性备份
  docnumhub version                         查看版本信息

常用启动参数：
  --config <path>       配置文件路径（默认：可执行文件同级 config.json）
  --listen <addr>       监听地址，默认 127.0.0.1:8080
  --data-dir <dir>      数据目录
  --jwt-ttl <分钟>      JWT 有效期（10–120，默认 30）
  --bcrypt-cost <10-14> bcrypt 代价因子（默认 12）`)
}

func runServer(args []string) error {
	cfg, err := config.Load(args)
	if err != nil {
		return fmt.Errorf("加载配置失败: %w", err)
	}
	logger := slog.New(logging.New(os.Stdout))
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
		if versionNum == migratedTo {
			logger.Info(fmt.Sprintf("数据库结构检查完成，当前版本 %d", migratedTo))
		} else {
			logger.Info(fmt.Sprintf("数据库迁移完成：版本 %d → %d", versionNum, migratedTo))
		}
	} else if _, mErr := store.Migrate(context.Background(), db.DB, ""); mErr != nil {
		return fmt.Errorf("数据库版本校验失败（请确认 auto_migrate 或先手动迁移）: %w", mErr)
	}

	if created, reset, sErr := bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg); sErr != nil {
		return fmt.Errorf("初始化内置管理员失败: %w", sErr)
	} else if created {
		logger.Info(fmt.Sprintf("已创建内置管理员账号 %s", bootstrap.DefaultUsername))
	} else if reset {
		logger.Warn(fmt.Sprintf("内置管理员 %s 的密码已重置为默认密码", bootstrap.DefaultUsername))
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
		logger.Info(fmt.Sprintf("服务已启动，监听地址 %s，版本 %s", cfg.ListenAddr, version))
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
		logger.Info(fmt.Sprintf("收到停机信号 %s，开始优雅停机", sig.String()))
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error(fmt.Sprintf("HTTP 优雅停机超时：%v", err))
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
