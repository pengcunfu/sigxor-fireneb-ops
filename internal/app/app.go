// Package app boots the Fireneb Ops platform independently of the transport
// that presents it. The command-line server and the Wails desktop app both
// call Start, so storage, background workers and the HTTP API stay identical.
package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"databak/internal/agent"
	"databak/internal/agentdist"
	"databak/internal/blob"
	"databak/internal/config"
	"databak/internal/metricalert"
	"databak/internal/notify"
	"databak/internal/probe"
	"databak/internal/retention"
	"databak/internal/secret"
	"databak/internal/storage"
	"databak/internal/storagecfg"
	"databak/internal/tunnel"
	"databak/internal/webapi"
)

// Options tunes a running instance.
type Options struct {
	// Version is stamped into /api/health and agent metadata.
	Version string
	// Desktop enables the reverse SSH tunnel and seeds the embedded agent
	// binaries into <data_dir>/updates.
	Desktop bool
	// SessionTTL overrides the admin login lifetime. Zero keeps the web
	// default (24 hours); the desktop uses 30 days.
	SessionTTL time.Duration
}

// Instance is one running platform process.
type Instance struct {
	URL     string
	DataDir string
	Cfg     *config.Config

	api    *webapi.Server
	srv    *http.Server
	sqlDB  *sql.DB
	cancel context.CancelFunc
	tunnel *tunnel.Manager

	serveErr chan error
	workers  sync.WaitGroup
	once     sync.Once
	stopErr  error
}

// Start opens storage, seeds defaults, starts the background workers and
// begins listening. It returns once the listener is accepting connections.
func Start(parent context.Context, cfg *config.Config, opts Options) (*Instance, error) {
	if cfg == nil {
		return nil, errors.New("app: nil config")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if parent == nil {
		parent = context.Background()
	}
	logger := slog.Default()

	if dir := dirOf(cfg.DBPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}

	db, err := storage.Open(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("open database handle: %w", err)
	}
	closeDB := func() { _ = sqlDB.Close() }

	users := storage.NewAdminStore(db)
	apps := storage.NewAppStore(db)
	keys := storage.NewAPIKeyStore(db)
	backups := storage.NewBackupStore(db)
	pending := storage.NewPendingUploadStore(db)
	probes := storage.NewProbeStore(db)
	heartbeats := storage.NewHeartbeatStore(db)
	events := storage.NewEventStore(db)
	settings := storage.NewSettingStore(db)
	hosts := storage.NewHostStore(db)
	agentKeys := storage.NewAgentKeyStore(db)
	metricRules := storage.NewMetricRuleStore(db)
	licenses := storage.NewLicenseStore(db)

	if err := bootstrapAdmin(users, cfg); err != nil {
		closeDB()
		return nil, fmt.Errorf("bootstrap admin: %w", err)
	}

	defaults := storagecfg.Defaults(cfg.DataDir)
	defaults["site_name"] = "炎序星图一体化运维中心"
	defaults["webhook_url"] = cfg.Notify.WebhookURL
	defaults["notify_enabled"] = "true"
	defaults["notify_min_severity"] = cfg.Notify.MinSeverity
	defaults["probe_result_retention_days"] = strconv.Itoa(cfg.Probe.ResultRetentionDays)
	defaults["event_retention_days"] = "90"
	defaults["host_snapshot_retention_days"] = "7"
	defaults["host_process_retention_days"] = "2"
	defaults["host_service_retention_days"] = "3"
	defaults["default_retention_count"] = strconv.Itoa(cfg.Retention.DefaultCount)
	defaults["default_retention_days"] = strconv.Itoa(cfg.Retention.DefaultDays)
	defaults["default_heartbeat_timeout_sec"] = strconv.Itoa(cfg.Heartbeat.DefaultStaleSeconds)
	defaults["max_upload_bytes"] = strconv.FormatInt(cfg.MaxUploadBytes, 10)
	if err := settings.EnsureDefaults(defaults); err != nil {
		closeDB()
		return nil, fmt.Errorf("seed settings: %w", err)
	}

	// The JWT secret is generated once and stored in SQLite, so restarts no
	// longer invalidate sessions and no environment variable is required.
	jwtSecret := cfg.JWTSecret
	if jwtSecret == "" {
		jwtSecret = settings.GetDefault("jwt_secret", "")
	}
	if jwtSecret == "" {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			closeDB()
			return nil, fmt.Errorf("generate jwt secret: %w", err)
		}
		jwtSecret = hex.EncodeToString(buf)
		if err := settings.Set("jwt_secret", jwtSecret); err != nil {
			closeDB()
			return nil, fmt.Errorf("store jwt secret: %w", err)
		}
		logger.Info("已生成 JWT 密钥并保存到数据库")
	}

	blobs := blob.NewManager(storagecfg.FromSettings(settings, cfg.DataDir))
	if msg := blobs.Error(); msg != "" {
		logger.Warn("存储后端配置不完整，请登录后台“设置 → 备份存储”修复", "err", msg)
	} else {
		blobInfo := blobs.Info()
		logger.Info("blob storage ready", "backend", blobInfo.Kind, "location", blobInfo.Location,
			"prefix", blobInfo.Prefix, "direct_upload", blobInfo.DirectUpload)
	}
	if n, err := blobs.SweepTemp(24 * time.Hour); err != nil {
		logger.Warn("sweep upload temp files", "err", err)
	} else if n > 0 {
		logger.Info("removed abandoned upload temp files", "count", n)
	}

	ctx, cancel := context.WithCancel(parent)

	runner := probe.NewRunner(probes, cfg.Probe.Concurrency, cfg.Probe.TickSeconds, logger)
	runner.MaxBody = cfg.Probe.MaxResponseBytes
	sweeper := &probe.Sweeper{Apps: apps, Heartbeats: heartbeats, Tick: 30 * time.Second, Log: logger}
	agentSweeper := &agent.Sweeper{Hosts: hosts, Tick: 30 * time.Second, Log: logger}
	metricEngine := &metricalert.Engine{Rules: metricRules, Hosts: hosts, Events: events, Log: logger}
	notifier := notify.New(events, apps, settings, logger)
	cleaner := &retention.Cleaner{
		Apps:     apps,
		Backups:  backups,
		Pending:  pending,
		Probes:   probes,
		Events:   events,
		Settings: settings,
		Hosts:    hosts,
		Blobs:    blobs,
		Log:      logger,
	}

	inst := &Instance{
		DataDir: cfg.DataDir,
		Cfg:     cfg,
		sqlDB:   sqlDB,
		cancel:  cancel,
	}

	startWorker := func(name string, fn func(context.Context)) {
		inst.workers.Add(1)
		go func() {
			defer inst.workers.Done()
			logger.Debug("worker started", "name", name)
			fn(ctx)
			logger.Debug("worker stopped", "name", name)
		}()
	}
	startWorker("probe-runner", runner.Run)
	startWorker("heartbeat-sweeper", sweeper.Run)
	startWorker("agent-sweeper", agentSweeper.Run)
	startWorker("notifier", notifier.Run)
	startWorker("retention", cleaner.Run)

	apiCfg := webapi.Config{
		Version:        opts.Version,
		Users:          users,
		Apps:           apps,
		Keys:           keys,
		Backups:        backups,
		Pending:        pending,
		Probes:         probes,
		Heartbeats:     heartbeats,
		Events:         events,
		Settings:       settings,
		Hosts:          hosts,
		AgentKeys:      agentKeys,
		MetricRules:    metricRules,
		MetricEngine:   metricEngine,
		Licenses:       licenses,
		Blobs:          blobs,
		Runner:         runner,
		JWTSecret:      jwtSecret,
		MaxUploadBytes: cfg.MaxUploadBytes,
		DataDir:        cfg.DataDir,
		CORSOrigins:    cfg.CORSOrigins,
		SessionTTL:     opts.SessionTTL,
		Defaults: webapi.Defaults{
			RetentionCount:      cfg.Retention.DefaultCount,
			RetentionDays:       cfg.Retention.DefaultDays,
			HeartbeatTimeoutSec: cfg.Heartbeat.DefaultStaleSeconds,
			ProbeTimeoutMs:      cfg.Probe.DefaultTimeoutSeconds * 1000,
		},
	}

	if opts.Desktop {
		// Make the SSH installer work out of the box: the agent builds that
		// match the desktop binary are already in <data_dir>/updates.
		if n, err := agentdist.Seed(filepath.Join(cfg.DataDir, "updates")); err != nil {
			logger.Warn("seed embedded agent binaries", "err", err)
		} else if n > 0 {
			logger.Info("已释放内置 agent 安装包", "count", n)
		}

		tun := tunnel.New(hosts, secret.New(jwtSecret), logger)
		apiCfg.Desktop = true
		apiCfg.AgentServerURL = tun.ServerURL
		apiCfg.TunnelStatus = tun.Status
		inst.tunnel = tun
	}

	api := webapi.New(apiCfg)
	inst.api = api

	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		cancel()
		if inst.tunnel != nil {
			inst.tunnel.Close()
		}
		inst.workers.Wait()
		closeDB()
		return nil, fmt.Errorf("listen on %s: %w", cfg.Listen, err)
	}

	srv := &http.Server{
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// WriteTimeout stays 0: large backup downloads stream for minutes.
	}
	inst.srv = srv
	inst.URL = PanelURL(listener.Addr().String())

	errCh := make(chan error, 1)
	inst.serveErr = errCh
	go func() {
		logger.Info("databak listening", "addr", listener.Addr().String(),
			"url", inst.URL, "version", opts.Version, "data", cfg.DataDir, "desktop", opts.Desktop)
		errCh <- srv.Serve(listener)
	}()
	// Surface an early Serve failure synchronously.
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			cancel()
			if inst.tunnel != nil {
				inst.tunnel.Close()
			}
			inst.workers.Wait()
			closeDB()
			return nil, fmt.Errorf("http server: %w", err)
		}
	case <-time.After(50 * time.Millisecond):
	}

	if inst.tunnel != nil {
		if err := inst.tunnel.Start(ctx, inst.URL); err != nil {
			_ = inst.Shutdown(context.Background())
			return nil, fmt.Errorf("start ssh tunnel manager: %w", err)
		}
	}
	return inst, nil
}

// ServeErr delivers the listener's terminal error. It is buffered, so reading
// it is optional.
func (i *Instance) ServeErr() <-chan error {
	if i == nil {
		return nil
	}
	return i.serveErr
}

// Shutdown stops the listener, background workers and every SSH tunnel.
// It is safe to call more than once.
func (i *Instance) Shutdown(ctx context.Context) error {
	if i == nil {
		return nil
	}
	i.once.Do(func() {
		if i.cancel != nil {
			i.cancel()
		}
		if i.tunnel != nil {
			i.tunnel.Close()
		}
		if i.srv != nil {
			if ctx == nil {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
			}
			if err := i.srv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
				i.stopErr = err
			}
		}
		i.workers.Wait()
		if i.sqlDB != nil {
			if err := i.sqlDB.Close(); err != nil && i.stopErr == nil {
				i.stopErr = err
			}
		}
	})
	return i.stopErr
}

// ResetAdmin replaces every admin account with the configured bootstrap
// account. It is used by the CLI's -reset-admin flag.
func ResetAdmin(cfg *config.Config) error {
	if cfg == nil {
		return errors.New("app: nil config")
	}
	if dir := dirOf(cfg.DBPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create database directory: %w", err)
		}
	}
	db, err := storage.Open(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("open database handle: %w", err)
	}
	defer sqlDB.Close()
	return resetBootstrapAdmin(storage.NewAdminStore(db), cfg)
}

// PanelURL turns a listen address into a URL an operator can click. Wildcard
// hosts (":8095", "0.0.0.0:8095", "[::]:8095") are reported as localhost.
func PanelURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func bootstrapAdmin(users *storage.AdminStore, cfg *config.Config) error {
	n, err := users.Count()
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	username := strings.TrimSpace(cfg.Bootstrap.AdminUsername)
	if username == "" {
		username = "admin@fireneb.com"
	}
	password := cfg.Bootstrap.AdminPassword
	generated := false
	if password == "" {
		password = randomPassword(16)
		generated = true
	}
	if _, err := users.Create(username, password, "管理员"); err != nil {
		return err
	}
	if generated {
		slog.Warn("首次启动已创建管理员，请立即记录并修改密码", "username", username, "password", password)
	} else if password == "password" {
		slog.Warn("正在使用默认管理员密码，请登录后立即修改", "username", username)
	} else {
		slog.Info("首次启动已创建管理员", "username", username)
	}
	return nil
}

func resetBootstrapAdmin(users *storage.AdminStore, cfg *config.Config) error {
	username := strings.TrimSpace(cfg.Bootstrap.AdminUsername)
	if username == "" {
		username = "admin@fireneb.com"
	}
	password := cfg.Bootstrap.AdminPassword
	if password == "" {
		return errors.New("bootstrap.admin_password 为空，无法重置；请先设置一个 ≥8 位的密码")
	}
	if _, err := users.ResetAll(username, password, "管理员"); err != nil {
		return err
	}
	if password == "password" {
		slog.Warn("管理员已重置为默认密码，请登录后立即修改", "username", username)
	} else {
		slog.Info("管理员已重置", "username", username)
	}
	return nil
}

func randomPassword(n int) string {
	const alphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "change-me-now"
	}
	for i := range buf {
		buf[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return string(buf)
}

func dirOf(path string) string {
	i := strings.LastIndexAny(path, `/\`)
	if i <= 0 {
		return ""
	}
	return path[:i]
}
