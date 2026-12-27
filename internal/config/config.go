package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	ListenAddr              string   `json:"listen_addr"`
	DataDir                 string   `json:"data_dir"`
	BackupDir               string   `json:"backup_dir"`
	ExportDir               string   `json:"export_dir"`
	DBBusyTimeoutMS         int      `json:"db_busy_timeout_ms"`
	WriteQueueTimeoutMS     int      `json:"write_queue_timeout_ms"`
	TxTimeoutMS             int      `json:"tx_timeout_ms"`
	DBMaxOpenConns          int      `json:"db_max_open_conns"`
	JWTSecret               string   `json:"jwt_secret"`
	JWTIssuer               string   `json:"jwt_issuer"`
	JWTAudience             string   `json:"jwt_audience"`
	JWTTTLMinutes           int      `json:"jwt_ttl_minutes"`
	BcryptCost              int      `json:"bcrypt_cost"`
	AutoMigrate             bool     `json:"auto_migrate"`
	ExportWorkerConcurrency int      `json:"export_worker_concurrency"`
	ExportDefaultRetention  int      `json:"export_default_retention"`
	TrustedProxies          []string `json:"trusted_proxies"`
	HTTPSMode               bool     `json:"https_enabled"`
	DefaultAdminEnabled     bool     `json:"default_admin_enabled"`
	DefaultAdminUsername    string   `json:"default_admin_username"`
	DefaultAdminPassword    string   `json:"default_admin_password"`
	ConfigPath              string   `json:"-"`
}

func Default(executableDir string) Config {
	return Config{
		ListenAddr:              "127.0.0.1:8080",
		DataDir:                 filepath.Join(executableDir, "data"),
		BackupDir:               filepath.Join(executableDir, "backups"),
		ExportDir:               filepath.Join(executableDir, "exports"),
		DBBusyTimeoutMS:         10000,
		WriteQueueTimeoutMS:     10000,
		TxTimeoutMS:             5000,
		DBMaxOpenConns:          16,
		JWTIssuer:               "docnumhub",
		JWTAudience:             "docnumhub-api",
		JWTTTLMinutes:           30,
		BcryptCost:              12,
		AutoMigrate:             true,
		ExportWorkerConcurrency: 2,
		ExportDefaultRetention:  10,
		DefaultAdminEnabled:     true,
		DefaultAdminUsername:    "admin",
		DefaultAdminPassword:    "admin@1234",
	}
}

func randomSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func atomicWriteJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Load 解析 flag > config.json > 默认值，并在首次运行时原子生成配置与随机密钥。
func Load(args []string) (Config, error) {
	exe, err := os.Executable()
	if err != nil {
		return Config{}, err
	}
	exeDir := filepath.Dir(exe)
	defaultCfgPath := filepath.Join(exeDir, "config.json")
	fsFlag := flag.NewFlagSet("docnumhub", flag.ContinueOnError)
	fsFlag.SetOutput(os.Stderr)
	configPathFlag := fsFlag.String("config", defaultCfgPath, "配置文件路径")
	listenFlag := fsFlag.String("listen", "", "HTTP 监听地址，如 0.0.0.0:8080")
	dataDirFlag := fsFlag.String("data-dir", "", "数据目录")
	ttlFlag := fsFlag.Int("jwt-ttl", 0, "JWT 有效分钟数")
	bcryptFlag := fsFlag.Int("bcrypt-cost", 0, "bcrypt cost")
	autoMigrateFlag := fsFlag.String("auto-migrate", "", "是否自动执行迁移 true/false")
	if err := fsFlag.Parse(args); err != nil {
		return Config{}, err
	}
	cfgPath, err := filepath.Abs(*configPathFlag)
	if err != nil {
		return Config{}, err
	}
	cfg := Default(filepath.Dir(cfgPath))
	created := false
	data, readErr := os.ReadFile(cfgPath)
	if readErr == nil {
		if err := json.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("解析 config.json 失败: %w", err)
		}
	} else if errors.Is(readErr, fs.ErrNotExist) {
		cfg.JWTSecret, err = randomSecret()
		if err != nil {
			return Config{}, err
		}
		created = true
	} else {
		return Config{}, readErr
	}
	if strings.TrimSpace(cfg.JWTSecret) == "" {
		cfg.JWTSecret, err = randomSecret()
		created = true
		if err != nil {
			return Config{}, err
		}
	}
	if *listenFlag != "" {
		cfg.ListenAddr = *listenFlag
	}
	if *dataDirFlag != "" {
		cfg.DataDir = *dataDirFlag
	}
	if *ttlFlag != 0 {
		cfg.JWTTTLMinutes = *ttlFlag
	}
	if *bcryptFlag != 0 {
		cfg.BcryptCost = *bcryptFlag
	}
	if *autoMigrateFlag != "" {
		v, parseErr := strconv.ParseBool(*autoMigrateFlag)
		if parseErr != nil {
			return Config{}, fmt.Errorf("auto-migrate 参数必须是 true 或 false")
		}
		cfg.AutoMigrate = v
	}
	if v := strings.TrimSpace(os.Getenv("DOCNUMHUB_DEFAULT_ADMIN_USERNAME")); v != "" {
		cfg.DefaultAdminUsername = v
	}
	if v := os.Getenv("DOCNUMHUB_DEFAULT_ADMIN_PASSWORD"); v != "" {
		cfg.DefaultAdminPassword = v
	}
	if strings.TrimSpace(cfg.DefaultAdminUsername) == "" {
		cfg.DefaultAdminUsername = "admin"
	}
	cfg.DefaultAdminUsername = strings.TrimSpace(cfg.DefaultAdminUsername)
	cfg.ConfigPath = cfgPath
	baseDir := filepath.Dir(cfgPath)
	resolveDir := func(p, fallback string) (string, error) {
		if strings.TrimSpace(p) == "" {
			p = fallback
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(baseDir, p)
		}
		return filepath.Abs(p)
	}
	cfg.DataDir, err = resolveDir(cfg.DataDir, "data")
	if err != nil {
		return Config{}, err
	}
	cfg.BackupDir, err = resolveDir(cfg.BackupDir, "backups")
	if err != nil {
		return Config{}, err
	}
	cfg.ExportDir, err = resolveDir(cfg.ExportDir, "exports")
	if err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	if created {
		// 只持久化属于本文件的字段；相对默认目录在生成配置时固化为绝对路径，避免移动 cwd 后变化。
		if err := os.MkdirAll(baseDir, 0o750); err != nil {
			return Config{}, err
		}
		if err := atomicWriteJSON(cfgPath, cfg); err != nil {
			return Config{}, fmt.Errorf("生成 config.json 失败: %w", err)
		}
	}
	for _, dir := range []string{cfg.DataDir, cfg.BackupDir, cfg.ExportDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return Config{}, fmt.Errorf("创建目录 %s 失败: %w", dir, err)
		}
	}
	return cfg, nil
}

// LoadExplicit 用于子命令在明确知道配置路径时加载或初始化配置。
func LoadExplicit(path string) (Config, error) {
	return Load([]string{"--config", path})
}

func (c Config) Validate() error {
	if c.JWTSecret == "" {
		return errors.New("jwt_secret 不能为空")
	}
	if c.JWTTTLMinutes < 10 || c.JWTTTLMinutes > 120 {
		return errors.New("jwt_ttl_minutes 必须在 10–120 之间")
	}
	if c.BcryptCost < 10 || c.BcryptCost > 14 {
		return errors.New("bcrypt_cost 必须在 10–14 之间")
	}
	if c.DBBusyTimeoutMS < 1000 || c.WriteQueueTimeoutMS < 1000 || c.TxTimeoutMS < 1000 {
		return errors.New("数据库与事务超时配置不能小于 1000 毫秒")
	}
	if c.DBMaxOpenConns < 4 || c.DBMaxOpenConns > 100 {
		return errors.New("db_max_open_conns 必须在 4–100 之间")
	}
	if c.ExportWorkerConcurrency < 1 || c.ExportWorkerConcurrency > 4 {
		return errors.New("export_worker_concurrency 必须在 1–4 之间")
	}
	if c.ExportDefaultRetention < 1 || c.ExportDefaultRetention > 100 {
		return errors.New("export_default_retention 必须在 1–100 之间")
	}
	return nil
}
