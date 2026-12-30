// Package config loads the small set of startup settings. Everything that can
// change at runtime (retention policy, webhook, site name) lives in the
// database and is edited from the admin UI; see internal/webapi/settings.go.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"SigxorOperations/internal/datadir"
)

// Config holds process-level settings only.
type Config struct {
	Listen         string   `yaml:"listen"`
	DataDir        string   `yaml:"data_dir"`
	DBPath         string   `yaml:"db_path"`
	JWTSecret      string   `yaml:"jwt_secret"`
	MaxUploadBytes int64    `yaml:"max_upload_bytes"`
	LogLevel       string   `yaml:"log_level"`
	CORSOrigins    []string `yaml:"cors_origins"`

	Bootstrap Bootstrap `yaml:"bootstrap"`
	Probe     Probe     `yaml:"probe"`
	Heartbeat Heartbeat `yaml:"heartbeat"`
	Retention Retention `yaml:"retention"`
	Notify    Notify    `yaml:"notify"`
}

type Bootstrap struct {
	AdminUsername string `yaml:"admin_username"`
	AdminPassword string `yaml:"admin_password"`
}

type Probe struct {
	Concurrency           int   `yaml:"concurrency"`
	DefaultTimeoutSeconds int   `yaml:"default_timeout_seconds"`
	TickSeconds           int   `yaml:"tick_seconds"`
	ResultRetentionDays   int   `yaml:"result_retention_days"`
	MaxResponseBytes      int64 `yaml:"-"`
}

type Heartbeat struct {
	DefaultStaleSeconds int `yaml:"default_stale_seconds"`
}

type Retention struct {
	DefaultDays  int `yaml:"default_days"`
	DefaultCount int `yaml:"default_count"`
}

type Notify struct {
	WebhookURL  string `yaml:"webhook_url"`
	MinSeverity string `yaml:"min_severity"`
}

// Defaults are development-friendly: a non-privileged port and data under ./data.
func Defaults() Config {
	return Config{
		Listen:         "127.0.0.1:8095",
		DataDir:        "./data",
		JWTSecret:      "",
		MaxUploadBytes: 2 << 30, // 2 GiB
		LogLevel:       "info",
		Bootstrap: Bootstrap{
			AdminUsername: "admin@fireneb.com",
			AdminPassword: "password",
		},
		Probe: Probe{
			Concurrency:           8,
			DefaultTimeoutSeconds: 5,
			TickSeconds:           5,
			ResultRetentionDays:   7,
			MaxResponseBytes:      1 << 20,
		},
		Heartbeat: Heartbeat{DefaultStaleSeconds: 180},
		Retention: Retention{DefaultDays: 30, DefaultCount: 20},
		Notify:    Notify{MinSeverity: "warning"},
	}
}

// Load reads the YAML file (if present), applies environment overrides, then
// validates. A missing file is not an error: built-in defaults apply.
func Load(path string) (*Config, error) {
	cfg := Defaults()
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			if !os.IsNotExist(err) {
				return nil, fmt.Errorf("read config: %w", err)
			}
		} else if err := yaml.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("parse config: %w", err)
		}
	}

	if v := os.Getenv("SIGXOROPERATIONS_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if v := os.Getenv("SIGXOROPERATIONS_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("SIGXOROPERATIONS_DB_PATH"); v != "" {
		cfg.DBPath = v
	}
	if v := os.Getenv("SIGXOROPERATIONS_JWT_SECRET"); v != "" {
		cfg.JWTSecret = v
	}
	if v := os.Getenv("SIGXOROPERATIONS_ADMIN_USERNAME"); v != "" {
		cfg.Bootstrap.AdminUsername = v
	}
	if v := os.Getenv("SIGXOROPERATIONS_ADMIN_PASSWORD"); v != "" {
		cfg.Bootstrap.AdminPassword = v
	}
	if v := os.Getenv("SIGXOROPERATIONS_LOG_LEVEL"); v != "" {
		cfg.LogLevel = v
	}
	if v := os.Getenv("SIGXOROPERATIONS_MAX_UPLOAD_BYTES"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("config: invalid SIGXOROPERATIONS_MAX_UPLOAD_BYTES: %w", err)
		}
		cfg.MaxUploadBytes = n
	}
	if strings.TrimSpace(cfg.DBPath) == "" {
		cfg.DBPath = filepath.Join(cfg.DataDir, datadir.DBFile)
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Validate runs the same checks Load applies, for callers (such as the
// desktop entry point) that build a Config in memory instead of reading YAML.
func (c *Config) Validate() error { return c.validate() }

func (c *Config) validate() error {
	if strings.TrimSpace(c.Listen) == "" {
		return fmt.Errorf("config: listen must not be empty")
	}
	if strings.TrimSpace(c.DataDir) == "" {
		return fmt.Errorf("config: data_dir must not be empty")
	}
	if strings.TrimSpace(c.DBPath) == "" {
		return fmt.Errorf("config: db_path must not be empty")
	}
	if c.MaxUploadBytes <= 0 {
		return fmt.Errorf("config: max_upload_bytes must be positive")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("config: invalid log_level %q", c.LogLevel)
	}
	if c.Probe.Concurrency < 1 {
		return fmt.Errorf("config: probe.concurrency must be >= 1")
	}
	if c.Probe.TickSeconds < 1 {
		return fmt.Errorf("config: probe.tick_seconds must be >= 1")
	}
	if c.Heartbeat.DefaultStaleSeconds < 30 {
		return fmt.Errorf("config: heartbeat.default_stale_seconds must be >= 30")
	}
	switch c.Notify.MinSeverity {
	case "info", "warning", "critical":
	default:
		return fmt.Errorf("config: invalid notify.min_severity %q", c.Notify.MinSeverity)
	}
	return nil
}
