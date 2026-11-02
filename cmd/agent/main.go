// Command agent runs the monitoring agent for the 炎序星图一体化运维中心（Fireneb Ops） platform: it
// collects local system metrics and POSTs them to the server on a fixed
// interval. Configure it with a YAML file (see agent.example.yaml):
//
//	agent -c agent.yaml
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"

	"databak/internal/agent/collector"
	"databak/internal/agentproto"
)

// version is stamped at build time via -ldflags "-X main.version=...".
var version = "dev"

type agentConfig struct {
	ServerURL          string `yaml:"server_url"`
	AgentKey           string `yaml:"agent_key"`
	IntervalSec        int    `yaml:"interval_sec"`
	ProcessIntervalSec int    `yaml:"process_interval_sec"`
	ServiceIntervalSec int    `yaml:"service_interval_sec"`
	ProcessTopN        int    `yaml:"process_top_n"`
	IDFile             string `yaml:"id_file"`
}

func main() {
	configPath := flag.String("c", "agent.yaml", "path to agent.yaml")
	showVersion := flag.Bool("version", false, "print version and exit")
	selfUpdate := flag.Bool("update", false, "check the server for a newer agent, replace this binary and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := loadConfig(*configPath)
	if err != nil {
		log.Error("load config", "err", err)
		os.Exit(1)
	}
	if cfg.ServerURL == "" || cfg.AgentKey == "" {
		log.Error("server_url 和 agent_key 必填，请检查 agent.yaml")
		os.Exit(1)
	}
	machineID, err := loadOrCreateMachineID(cfg.IDFile)
	if err != nil {
		log.Error("machine id", "err", err)
		os.Exit(1)
	}

	if *selfUpdate {
		if err := runSelfUpdate(cfg, log); err != nil {
			log.Error("self update", "err", err)
			os.Exit(1)
		}
		return
	}

	// A previous Windows self-update leaves the old binary behind; clean it up.
	if old := runningExe() + ".old"; fileExists(old) {
		_ = os.Remove(old)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	reporter := &httpReporter{url: cfg.ServerURL, key: cfg.AgentKey}
	rep := collector.New(reporter, collector.Config{
		IntervalSec:        cfg.IntervalSec,
		ProcessIntervalSec: cfg.ProcessIntervalSec,
		ServiceIntervalSec: cfg.ServiceIntervalSec,
		ProcessTopN:        cfg.ProcessTopN,
		MachineID:          machineID,
		AgentVersion:       version,
	}, log)
	log.Info("agent starting", "server", cfg.ServerURL, "machineId", machineID, "version", version)
	rep.Run(ctx)
	log.Info("agent stopped")
}

func loadConfig(path string) (*agentConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg agentConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.IDFile == "" {
		// Default: next to the config file, so a service run with an absolute
		// -c path keeps a stable identity.
		cfg.IDFile = filepath.Join(filepath.Dir(path), "agent.id")
	}
	cfg.ServerURL = strings.TrimRight(cfg.ServerURL, "/")
	return &cfg, nil
}

// loadOrCreateMachineID reads the persistent machine fingerprint, generating a
// random UUID-shaped id on first run.
func loadOrCreateMachineID(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		if id := string(bytes.TrimSpace(b)); id != "" {
			return id, nil
		}
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	buf[6] = (buf[6] & 0x0f) | 0x40 // uuid v4 bits
	buf[8] = (buf[8] & 0x3f) | 0x80
	id := fmt.Sprintf("%x-%x-%x-%x-%x", buf[0:4], buf[4:6], buf[6:8], buf[8:10], buf[10:16])
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(id), 0o600); err != nil {
		return "", err
	}
	return id, nil
}

// runSelfUpdate asks the server for a newer agent build, downloads it and
// replaces the running binary. On Windows the running exe is renamed to
// .old (allowed while running) and removed on the next start.
func runSelfUpdate(cfg *agentConfig, log *slog.Logger) error {
	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	exePath, err = filepath.Abs(exePath)
	if err != nil {
		return err
	}

	client := &http.Client{Timeout: 60 * time.Second}
	checkURL := fmt.Sprintf("%s/api/v1/agent/update/check?version=%s&os=%s&arch=%s",
		cfg.ServerURL, version, runtime.GOOS, runtime.GOARCH)
	req, err := http.NewRequest(http.MethodGet, checkURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Agent-Key", cfg.AgentKey)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("check: %w", err)
	}
	var avail struct {
		Available bool   `json:"available"`
		Version   string `json:"version"`
		Filename  string `json:"filename"`
		URL       string `json:"url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&avail); err != nil {
		resp.Body.Close()
		return fmt.Errorf("check response: %w", err)
	}
	resp.Body.Close()
	if !avail.Available {
		log.Info("已是最新版本", "version", version)
		return nil
	}

	log.Info("发现新版本，开始下载", "from", version, "to", avail.Version)
	dlReq, err := http.NewRequest(http.MethodGet, cfg.ServerURL+avail.URL, nil)
	if err != nil {
		return err
	}
	dlReq.Header.Set("X-Agent-Key", cfg.AgentKey)
	dl, err := client.Do(dlReq)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	defer dl.Body.Close()
	if dl.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned %s", dl.Status)
	}

	tmp := exePath + ".update"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, dl.Body); err != nil {
		out.Close()
		os.Remove(tmp)
		return fmt.Errorf("write: %w", err)
	}
	if err := out.Close(); err != nil {
		return err
	}

	if runtime.GOOS == "windows" {
		// The running exe cannot be overwritten, but it can be renamed.
		if err := os.Rename(exePath, exePath+".old"); err != nil {
			os.Remove(tmp)
			return fmt.Errorf("rename current exe: %w", err)
		}
	}
	if err := os.Rename(tmp, exePath); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	log.Info("更新完成，请重启 agent 服务（systemctl restart fireneb-ops-agent / sc.exe start fireneb-ops-agent）",
		"version", avail.Version)
	return nil
}

func runningExe() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// httpReporter POSTs each report to /api/v1/agent/report with the agent key.
type httpReporter struct {
	url string
	key string
}

func (h *httpReporter) Report(rep *agentproto.Report) error {
	body, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, h.url+"/api/v1/agent/report", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Agent-Key", h.key)
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server returned %s", resp.Status)
	}
	return nil
}
