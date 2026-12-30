package config

import (
	"os"
	"path/filepath"
	"testing"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"SIGXOROPERATIONS_LISTEN", "SIGXOROPERATIONS_DATA_DIR", "SIGXOROPERATIONS_DB_PATH", "SIGXOROPERATIONS_JWT_SECRET",
		"SIGXOROPERATIONS_ADMIN_USERNAME", "SIGXOROPERATIONS_ADMIN_PASSWORD", "SIGXOROPERATIONS_LOG_LEVEL",
		"SIGXOROPERATIONS_MAX_UPLOAD_BYTES",
	} {
		t.Setenv(k, "")
	}
}

func TestDefaultsWithoutFile(t *testing.T) {
	clearEnv(t)
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != "127.0.0.1:8095" {
		t.Fatalf("listen = %q, want 127.0.0.1:8095", cfg.Listen)
	}
	wantDB := filepath.Join("data", "sigxor-operations.db")
	if cfg.DBPath != wantDB {
		t.Fatalf("db_path = %q, want %q", cfg.DBPath, wantDB)
	}
	if cfg.MaxUploadBytes != 2<<30 {
		t.Fatalf("max_upload_bytes = %d", cfg.MaxUploadBytes)
	}
	if cfg.Bootstrap.AdminUsername != "admin@fireneb.com" || cfg.Bootstrap.AdminPassword != "password" {
		t.Fatalf("bootstrap = %+v", cfg.Bootstrap)
	}
}

func TestYAMLAndEnvOverrides(t *testing.T) {
	clearEnv(t)
	path := filepath.Join(t.TempDir(), "config.yaml")
	yaml := "listen: \":19090\"\nprobe:\n  concurrency: 3\nretention:\n  default_days: 7\n"
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SIGXOROPERATIONS_DATA_DIR", "./custom-data")
	t.Setenv("SIGXOROPERATIONS_JWT_SECRET", "env-secret")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != ":19090" {
		t.Fatalf("listen = %q", cfg.Listen)
	}
	if cfg.Probe.Concurrency != 3 {
		t.Fatalf("concurrency = %d", cfg.Probe.Concurrency)
	}
	if cfg.Retention.DefaultDays != 7 {
		t.Fatalf("retention days = %d", cfg.Retention.DefaultDays)
	}
	if cfg.JWTSecret != "env-secret" {
		t.Fatalf("jwt secret not overridden")
	}
	if cfg.DBPath != filepath.Join("custom-data", "sigxor-operations.db") {
		t.Fatalf("db path = %q", cfg.DBPath)
	}
}

func TestInvalidValuesRejected(t *testing.T) {
	clearEnv(t)
	for name, body := range map[string]string{
		"log level": "log_level: verbose\n",
		"upload":    "max_upload_bytes: 0\n",
		"probe":     "probe:\n  concurrency: 0\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil {
				t.Fatalf("expected error for %s", name)
			}
		})
	}
}
