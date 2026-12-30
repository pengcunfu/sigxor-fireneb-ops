package webapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"SigxorOperations/internal/storage"
)

// settingDefaults are seeded at startup and shown when a key is absent.
var settingDefaults = map[string]string{
	"site_name":                     "燧岚运维",
	"webhook_url":                   "",
	"notify_enabled":                "true",
	"notify_min_severity":           "warning",
	"probe_result_retention_days":   "7",
	"event_retention_days":          "90",
	"host_snapshot_retention_days":  "7",
	"host_process_retention_days":   "2",
	"host_service_retention_days":   "3",
	"default_retention_count":       "20",
	"default_retention_days":        "30",
	"default_heartbeat_timeout_sec": "180",
	"max_upload_bytes":              "2147483648",
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	all, err := s.cfg.Settings.All()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取设置失败")
		return
	}
	out := make(map[string]string, len(settingDefaults))
	for k, v := range settingDefaults {
		if cur, ok := all[k]; ok {
			v = cur
		}
		out[k] = v
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	var req map[string]string
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体必须是字符串键值对")
		return
	}
	if len(req) == 0 {
		writeError(w, http.StatusBadRequest, "没有需要保存的设置")
		return
	}
	for k, v := range req {
		if _, ok := settingDefaults[k]; !ok {
			writeError(w, http.StatusBadRequest, "未知设置项: "+k)
			return
		}
		if err := validateSetting(k, v); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := s.cfg.Settings.SetMany(req); err != nil {
		writeError(w, http.StatusInternalServerError, "保存设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func validateSetting(key, value string) error {
	v := strings.TrimSpace(value)
	switch key {
	case "site_name":
		if len([]rune(v)) > 64 {
			return clientError("site_name 最多 64 个字符")
		}
	case "webhook_url":
		if v != "" {
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return clientError("webhook_url 必须是 http/https 地址")
			}
		}
	case "notify_enabled":
		if v != "true" && v != "false" {
			return clientError("notify_enabled 只能是 true 或 false")
		}
	case "notify_min_severity":
		switch v {
		case storage.SeverityInfo, storage.SeverityWarning, storage.SeverityCritical:
		default:
			return clientError("notify_min_severity 只能是 info/warning/critical")
		}
	case "probe_result_retention_days", "event_retention_days":
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 3650 {
			return clientError(key + " 必须在 0..3650 之间（0 表示永久保留）")
		}
	case "default_retention_count":
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 10000 {
			return clientError("default_retention_count 必须在 0..10000 之间")
		}
	case "default_retention_days":
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 3650 {
			return clientError("default_retention_days 必须在 0..3650 之间")
		}
	case "default_heartbeat_timeout_sec":
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 86400 {
			return clientError("default_heartbeat_timeout_sec 必须在 0..86400 之间")
		}
	case "max_upload_bytes":
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 || n > 1<<40 {
			return clientError("max_upload_bytes 必须在 1..1099511627776 之间")
		}
	}
	return nil
}

// maxUploadBytes reads the runtime limit, falling back to the startup value.
func (s *Server) maxUploadBytes() int64 {
	raw := s.cfg.Settings.GetDefault("max_upload_bytes", "")
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		n = s.cfg.MaxUploadBytes
	}
	if n <= 0 {
		n = 2 << 30
	}
	return n
}

// settingInt reads an integer setting with a fallback.
func (s *Server) settingInt(key string, def int) int {
	raw := s.cfg.Settings.GetDefault(key, "")
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

// testWebhook sends a synthetic payload so the operator can verify the URL.
func (s *Server) testWebhook(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(s.cfg.Settings.GetDefault("webhook_url", ""))
	if raw == "" {
		writeError(w, http.StatusBadRequest, "尚未配置 webhook_url")
		return
	}
	body, _ := json.Marshal(map[string]any{
		"source": "sigxoroperations",
		"test":   true,
		"event": map[string]any{
			"kind":      "test",
			"severity":  "info",
			"title":     "sigxoroperations 测试通知",
			"message":   "如果你看到这条消息，说明 webhook 配置正确",
			"createdAt": time.Now().UTC().Format(time.RFC3339),
		},
	})
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, raw, bytes.NewReader(body))
	if err != nil {
		writeError(w, http.StatusBadRequest, "webhook 地址无效")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "发送失败: "+err.Error())
		return
	}
	defer resp.Body.Close()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": resp.StatusCode})
}
