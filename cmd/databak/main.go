// Command databak runs the self-hosted backup and health-monitoring platform:
// admin UI, open API, probe scheduler, heartbeat sweeper and retention cleaner.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"databak/internal/agent"
	"databak/internal/blob"
	"databak/internal/config"
	"databak/internal/metricalert"
	"databak/internal/notify"
	"databak/internal/probe"
	"databak/internal/retention"
	"databak/internal/storage"
	"databak/internal/storagecfg"
	"databak/internal/webapi"
)

// version is stamped at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	configPath := flag.String("config", "", "path to YAML config file")
	resetAdmin := flag.Bool("reset-admin", false, "reset the bootstrap admin account from config and exit")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fatal("config", err)
	}
	setLogLevel(cfg.LogLevel)

	if dir := dirOf(cfg.DBPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fatal("create database directory", err)
		}
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		fatal("create data directory", err)
	}

	db, err := storage.Open(cfg.DBPath)
	if err != nil {
		fatal("open database", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		fatal("open database handle", err)
	}
	defer sqlDB.Close()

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

	if *resetAdmin {
		if err := resetBootstrapAdmin(users, cfg); err != nil {
			fatal("reset admin", err)
		}
		return
	}

	if err := bootstrapAdmin(users, cfg); err != nil {
		fatal("bootstrap admin", err)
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
		fatal("seed settings", err)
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
			fatal("generate jwt secret", err)
		}
		jwtSecret = hex.EncodeToString(buf)
		if err := settings.Set("jwt_secret", jwtSecret); err != nil {
			fatal("store jwt secret", err)
		}
		slog.Info("已生成 JWT 密钥并保存到数据库")
	}

	// Storage is configured in the admin UI and persisted in SQLite. A broken
	// configuration must not prevent login, otherwise the operator could not
	// fix it.
	blobs := blob.NewManager(storagecfg.FromSettings(settings, cfg.DataDir))
	if msg := blobs.Error(); msg != "" {
		slog.Warn("存储后端配置不完整，请登录后台“设置 → 备份存储”修复", "err", msg)
	} else {
		blobInfo := blobs.Info()
		slog.Info("blob storage ready", "backend", blobInfo.Kind, "location", blobInfo.Location,
			"prefix", blobInfo.Prefix, "direct_upload", blobInfo.DirectUpload)
	}
	if n, err := blobs.SweepTemp(24 * time.Hour); err != nil {
		slog.Warn("sweep upload temp files", "err", err)
	} else if n > 0 {
		slog.Info("removed abandoned upload temp files", "count", n)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runner := probe.NewRunner(probes, cfg.Probe.Concurrency, cfg.Probe.TickSeconds, slog.Default())
	runner.MaxBody = cfg.Probe.MaxResponseBytes
	sweeper := &probe.Sweeper{Apps: apps, Heartbeats: heartbeats, Tick: 30 * time.Second, Log: slog.Default()}
	agentSweeper := &agent.Sweeper{Hosts: hosts, Tick: 30 * time.Second, Log: slog.Default()}
	metricEngine := &metricalert.Engine{
		Rules:  metricRules,
		Hosts:  hosts,
		Events: events,
		Log:    slog.Default(),
	}
	notifier := notify.New(events, apps, settings, slog.Default())
	cleaner := &retention.Cleaner{
		Apps:     apps,
		Backups:  backups,
		Pending:  pending,
		Probes:   probes,
		Events:   events,
		Settings: settings,
		Hosts:    hosts,
		Blobs:    blobs,
		Log:      slog.Default(),
	}

	var workers sync.WaitGroup
	start := func(name string, fn func(context.Context)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			slog.Debug("worker started", "name", name)
			fn(ctx)
			slog.Debug("worker stopped", "name", name)
		}()
	}
	start("probe-runner", runner.Run)
	start("heartbeat-sweeper", sweeper.Run)
	start("agent-sweeper", agentSweeper.Run)
	start("notifier", notifier.Run)
	start("retention", cleaner.Run)

	api := webapi.New(webapi.Config{
		Version:        version,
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
		Defaults: webapi.Defaults{
			RetentionCount:      cfg.Retention.DefaultCount,
			RetentionDays:       cfg.Retention.DefaultDays,
			HeartbeatTimeoutSec: cfg.Heartbeat.DefaultStaleSeconds,
			ProbeTimeoutMs:      cfg.Probe.DefaultTimeoutSeconds * 1000,
		},
	})

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// WriteTimeout stays 0: large backup downloads stream for minutes.
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("databak listening", "addr", cfg.Listen, "url", panelURL(cfg.Listen), "version", version, "data", cfg.DataDir)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			stop()
			workers.Wait()
			fatal("http server", err)
		}
	case <-ctx.Done():
		slog.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(shutdownCtx)
		cancel()
	}
	workers.Wait()
}

// panelURL turns a listen address into a URL an operator can click. Wildcard
// hosts (":8095", "0.0.0.0:8095", "[::]:8095") are reported as localhost.
func panelURL(addr string) string {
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

// resetBootstrapAdmin implements the explicit -reset-admin flag. It replaces
// all admin accounts with the configured bootstrap account, so use it only when
// locked out or intentionally resetting access.
func resetBootstrapAdmin(users *storage.AdminStore, cfg *config.Config) error {
	username := strings.TrimSpace(cfg.Bootstrap.AdminUsername)
	if username == "" {
		username = "admin@fireneb.com"
	}
	password := cfg.Bootstrap.AdminPassword
	if password == "" {
		return fmt.Errorf("bootstrap.admin_password 为空，无法重置；请先设置一个 ≥8 位的密码")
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

func setLogLevel(level string) {
	var l slog.Level
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	slog.SetLogLoggerLevel(l)
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: l})))
}

func dirOf(path string) string {
	i := strings.LastIndexAny(path, `/\`)
	if i <= 0 {
		return ""
	}
	return path[:i]
}

func fatal(what string, err error) {
	slog.Error(what, "err", err)
	fmt.Fprintln(os.Stderr, "fatal:", what+":", err)
	os.Exit(1)
}
