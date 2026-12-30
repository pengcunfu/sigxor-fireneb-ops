// Package webapi exposes the admin API, the open /api/v1 API and the embedded
// admin UI.
package webapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"SigxorOperations/docs"
	"SigxorOperations/frontend"
	"SigxorOperations/internal/blob"
	"SigxorOperations/internal/metricalert"
	"SigxorOperations/internal/probe"
	"SigxorOperations/internal/secret"
	"SigxorOperations/internal/storage"
)

// BlobStore is the storage surface the API depends on. *blob.Manager
// implements it; tests can substitute a fake direct-upload backend.
type BlobStore interface {
	blob.Backend
	Direct() (blob.DirectBackend, error)
	Error() string
	Reload(blob.Config) error
}

// Config wires the API to storage and background services.
type Config struct {
	Version        string
	Users          *storage.AdminStore
	Apps           *storage.AppStore
	Keys           *storage.APIKeyStore
	Backups        *storage.BackupStore
	Pending        *storage.PendingUploadStore
	Probes         *storage.ProbeStore
	Heartbeats     *storage.HeartbeatStore
	Events         *storage.EventStore
	Settings       *storage.SettingStore
	Hosts          *storage.HostStore
	AgentKeys      *storage.AgentKeyStore
	MetricRules    *storage.MetricRuleStore
	MetricEngine   *metricalert.Engine
	Licenses       *storage.LicenseStore
	Blobs          BlobStore
	Runner         *probe.Runner
	JWTSecret      string
	MaxUploadBytes int64
	DataDir        string
	CORSOrigins    []string
	Defaults       Defaults
	// SessionTTL is the admin login lifetime. Zero keeps the 24 hour default.
	// The desktop app uses a long TTL so reopening the app does not force a
	// fresh login.
	SessionTTL time.Duration

	// Desktop turns on the desktop-specific agent flow: installs receive the
	// reverse-tunnel URL instead of the request origin. AgentServerURL and
	// TunnelStatus are wired to the tunnel manager by the desktop app.
	Desktop bool
	// DesktopSecret authorizes /api/auth/desktop. The desktop process embeds
	// it in the splash page so the WebView can open a session without a login
	// form while other local callers and the agent tunnel cannot.
	DesktopSecret  string
	AgentServerURL func(hostID uint) string
	TunnelStatus   func(hostID uint) (state, errMsg string)
}

// Defaults are applied to newly created apps.
type Defaults struct {
	RetentionCount      int
	RetentionDays       int
	HeartbeatTimeoutSec int
	ProbeTimeoutMs      int
}

// Server holds the HTTP dependencies.
type Server struct {
	cfg        Config
	tokens     *tokenManager
	started    time.Time
	indexHTML  []byte
	static     http.Handler
	limiter    *rateLimiter
	loginGuard *loginGuard
	secrets    *secret.Cipher

	agentConnsMu sync.Mutex
	agentConns   map[uint]*agentWSClient
}

// New builds the server. The embedded UI is read once at startup.
func New(cfg Config) *Server {
	s := &Server{
		cfg:        cfg,
		tokens:     newTokenManager(cfg.JWTSecret, cfg.SessionTTL),
		started:    time.Now(),
		limiter:    newRateLimiter(time.Minute, 300),
		loginGuard: newLoginGuard(),
		secrets:    secret.New(cfg.JWTSecret),
		agentConns: make(map[uint]*agentWSClient),
	}
	sub, err := fs.Sub(frontend.FS, "dist")
	if err != nil {
		slog.Error("webapi: embedded static files", "err", err)
		return s
	}
	if index, err := fs.ReadFile(sub, "index.html"); err == nil {
		s.indexHTML = index
	} else {
		slog.Error("webapi: read index.html", "err", err)
	}
	files := http.FileServer(http.FS(sub))
	// Vite fingerprints every file under /assets, so those can be cached
	// forever. index.html itself is served with no-cache below.
	s.static = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
	return s
}

// Handler returns the fully routed HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// public
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/openapi.yaml", s.openapiDoc)
	mux.HandleFunc("GET /api/docs/{name}", s.docFile)
	mux.HandleFunc("POST /api/auth/login", s.limit(s.limiter, s.login))
	mux.HandleFunc("POST /api/auth/desktop", s.desktopLogin)
	mux.HandleFunc("POST /api/auth/logout", s.logout)

	// license verification for client software (public, rate limited harder)
	mux.HandleFunc("POST /api/v1/licenses/verify", s.limit(newRateLimiter(time.Minute, 60), s.verifyLicense))
	mux.HandleFunc("POST /api/v1/licenses/activate", s.limit(newRateLimiter(time.Minute, 60), s.activateLicense))

	// admin session
	mux.HandleFunc("GET /api/me", s.requireAuth(s.me))
	mux.HandleFunc("PATCH /api/me", s.requireAuth(s.updateMe))
	mux.HandleFunc("GET /api/runtime", s.requireAuth(s.runtimeInfo))
	mux.HandleFunc("GET /api/overview", s.requireAuth(s.overview))

	// apps and credentials
	mux.HandleFunc("GET /api/apps", s.requireAuth(s.listApps))
	mux.HandleFunc("POST /api/apps", s.requireAuth(s.createApp))
	mux.HandleFunc("GET /api/apps/{id}", s.requireAuth(s.getApp))
	mux.HandleFunc("PATCH /api/apps/{id}", s.requireAuth(s.updateApp))
	mux.HandleFunc("DELETE /api/apps/{id}", s.requireAuth(s.archiveApp))
	mux.HandleFunc("GET /api/apps/{id}/keys", s.requireAuth(s.listKeys))
	mux.HandleFunc("POST /api/apps/{id}/keys", s.requireAuth(s.createKey))
	mux.HandleFunc("DELETE /api/apps/{id}/keys/{keyId}", s.requireAuth(s.revokeKey))
	mux.HandleFunc("GET /api/apps/{id}/heartbeats", s.requireAuth(s.listAppHeartbeats))
	mux.HandleFunc("GET /api/apps/{id}/probes", s.requireAuth(s.listAppProbes))
	mux.HandleFunc("GET /api/apps/{id}/backups", s.requireAuth(s.listAppBackups))

	// backups
	mux.HandleFunc("GET /api/backups", s.requireAuth(s.listBackups))
	mux.HandleFunc("POST /api/backups", s.requireAuth(s.adminUpload))
	mux.HandleFunc("POST /api/backups/presign", s.requireAuth(s.adminPresign))
	mux.HandleFunc("POST /api/backups/complete", s.requireAuth(s.adminComplete))
	mux.HandleFunc("GET /api/backups/{id}", s.requireAuth(s.getBackup))
	mux.HandleFunc("DELETE /api/backups/{id}", s.requireAuth(s.deleteBackup))
	mux.HandleFunc("GET /api/backups/{id}/download", s.requireAuthOrCookie(s.downloadBackup))

	// probes
	mux.HandleFunc("GET /api/probes", s.requireAuth(s.listProbes))
	mux.HandleFunc("POST /api/probes", s.requireAuth(s.createProbe))
	mux.HandleFunc("GET /api/probes/{id}", s.requireAuth(s.getProbe))
	mux.HandleFunc("PATCH /api/probes/{id}", s.requireAuth(s.updateProbe))
	mux.HandleFunc("DELETE /api/probes/{id}", s.requireAuth(s.deleteProbe))
	mux.HandleFunc("POST /api/probes/{id}/check", s.requireAuth(s.checkProbe))
	mux.HandleFunc("GET /api/probes/{id}/results", s.requireAuth(s.listProbeResults))

	// events
	mux.HandleFunc("GET /api/events", s.requireAuth(s.listEvents))
	mux.HandleFunc("POST /api/events/{id}/ack", s.requireAuth(s.ackEvent))
	mux.HandleFunc("POST /api/events/ack-all", s.requireAuth(s.ackAllEvents))

	// runtime settings
	mux.HandleFunc("GET /api/settings", s.requireAuth(s.getSettings))
	mux.HandleFunc("PUT /api/settings", s.requireAuth(s.updateSettings))
	mux.HandleFunc("POST /api/settings/test-webhook", s.requireAuth(s.testWebhook))

	// storage backend configuration (persisted in SQLite, edited in the UI)
	mux.HandleFunc("GET /api/storage", s.requireAuth(s.storageInfo))
	mux.HandleFunc("GET /api/storage/config", s.requireAuth(s.getStorageConfig))
	mux.HandleFunc("PUT /api/storage/config", s.requireAuth(s.updateStorageConfig))
	mux.HandleFunc("POST /api/storage/test", s.requireAuth(s.testStorage))

	// open API for applications (X-API-Key)
	mux.HandleFunc("GET /api/v1/status", s.requireAPIKey(s.v1Status))
	mux.HandleFunc("GET /api/v1/app", s.requireAPIKey(s.v1App))
	mux.HandleFunc("POST /api/v1/backups", s.requireAPIKey(s.v1Upload))
	mux.HandleFunc("POST /api/v1/backups/presign", s.requireAPIKey(s.v1Presign))
	mux.HandleFunc("POST /api/v1/backups/complete", s.requireAPIKey(s.v1Complete))
	mux.HandleFunc("GET /api/v1/backups", s.requireAPIKey(s.v1ListBackups))
	mux.HandleFunc("GET /api/v1/backups/{id}", s.requireAPIKey(s.v1GetBackup))
	mux.HandleFunc("DELETE /api/v1/backups/{id}", s.requireAPIKey(s.v1DeleteBackup))
	mux.HandleFunc("GET /api/v1/backups/{id}/download", s.requireAPIKey(s.v1DownloadBackup))
	mux.HandleFunc("POST /api/v1/heartbeat", s.requireAPIKey(s.v1Heartbeat))
	mux.HandleFunc("GET /api/v1/heartbeat", s.requireAPIKey(s.v1ListHeartbeats))

	// agent API (X-Agent-Key) and host management
	mux.HandleFunc("GET /api/v1/agent/ws", s.requireAgentKey(s.agentWS))
	mux.HandleFunc("GET /api/hosts", s.requireAuth(s.listHosts))
	mux.HandleFunc("POST /api/hosts", s.requireAuth(s.createHost))
	mux.HandleFunc("GET /api/hosts/{id}", s.requireAuth(s.getHost))
	mux.HandleFunc("PATCH /api/hosts/{id}", s.requireAuth(s.updateHost))
	mux.HandleFunc("DELETE /api/hosts/{id}", s.requireAuth(s.archiveHost))
	mux.HandleFunc("GET /api/hosts/{id}/keys", s.requireAuth(s.listHostKeys))
	mux.HandleFunc("POST /api/hosts/{id}/keys", s.requireAuth(s.createHostKey))
	mux.HandleFunc("DELETE /api/hosts/{id}/keys/{keyId}", s.requireAuth(s.revokeHostKey))
	mux.HandleFunc("POST /api/hosts/{id}/install-agent", s.requireAuth(s.installAgent))
	mux.HandleFunc("GET /api/hosts/{id}/terminal", s.requireAuthOrCookie(s.hostTerminal))
	mux.HandleFunc("GET /api/hosts/{id}/metrics/history", s.requireAuth(s.hostHistory))
	mux.HandleFunc("GET /api/hosts/{id}/processes", s.requireAuth(s.hostProcesses))
	mux.HandleFunc("GET /api/hosts/{id}/processes/names", s.requireAuth(s.hostProcessNames))
	mux.HandleFunc("GET /api/hosts/{id}/services", s.requireAuth(s.hostServices))
	mux.HandleFunc("GET /api/hosts/{id}/services/names", s.requireAuth(s.hostServiceNames))

	// metric alert rules
	mux.HandleFunc("GET /api/metric-rules", s.requireAuth(s.listMetricRules))
	mux.HandleFunc("POST /api/metric-rules", s.requireAuth(s.createMetricRule))
	mux.HandleFunc("PUT /api/metric-rules/{id}", s.requireAuth(s.updateMetricRule))
	mux.HandleFunc("DELETE /api/metric-rules/{id}", s.requireAuth(s.deleteMetricRule))

	// software licenses
	mux.HandleFunc("GET /api/licenses", s.requireAuth(s.listLicenses))
	mux.HandleFunc("POST /api/licenses", s.requireAuth(s.createLicense))
	mux.HandleFunc("POST /api/licenses/{id}/revoke", s.requireAuth(s.revokeLicense))
	mux.HandleFunc("POST /api/licenses/{id}/restore", s.requireAuth(s.restoreLicense))
	mux.HandleFunc("POST /api/licenses/{id}/extend", s.requireAuth(s.extendLicense))
	mux.HandleFunc("DELETE /api/licenses/{id}", s.requireAuth(s.deleteLicense))
	mux.HandleFunc("GET /api/licenses/stats", s.requireAuth(s.licenseStats))
	mux.HandleFunc("GET /api/license-audits", s.requireAuth(s.listLicenseAudits))

	// agent update distribution
	mux.HandleFunc("GET /api/updates", s.requireAuth(s.adminListUpdates))
	mux.HandleFunc("POST /api/updates", s.requireAuth(s.adminUploadUpdate))
	mux.HandleFunc("DELETE /api/updates/{name}", s.requireAuth(s.adminDeleteUpdate))
	mux.HandleFunc("GET /api/v1/agent/update/check", s.requireAgentKey(s.agentUpdateCheck))
	mux.HandleFunc("GET /api/v1/agent/update/download/{name}", s.requireAgentKey(s.agentUpdateDownload))

	// embedded admin UI
	mux.Handle("GET /assets/", s.static)
	mux.Handle("GET /favicon.svg", s.static)
	mux.HandleFunc("GET /api/", s.apiNotFound)
	mux.HandleFunc("GET /", s.index)

	return logMiddleware(corsMiddleware(s.cfg.CORSOrigins, mux))
}

// --- handlers that need no other file ---

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"version":  s.cfg.Version,
		"time":     time.Now().UTC().Format(time.RFC3339),
		"uptimeMs": time.Since(s.started).Milliseconds(),
	})
}

func (s *Server) openapiDoc(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	_, _ = w.Write(docs.OpenAPI)
}

// docFile serves the embedded markdown docs to the web UI. Only the two
// known files are exposed; the allowlist also rules out path traversal.
func (s *Server) docFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	switch name {
	case "README.md", "API.md":
	default:
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	}
	data, err := docs.FS.ReadFile(name)
	if err != nil {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		s.apiNotFound(w, r)
		return
	}
	if len(s.indexHTML) == 0 {
		http.Error(w, "admin UI not embedded", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(s.indexHTML)
}

func (s *Server) apiNotFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "接口不存在")
}

// --- middleware ---

func logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if !strings.HasPrefix(r.URL.Path, "/assets/") {
			slog.Debug("http", "method", r.Method, "path", r.URL.Path, "dur", time.Since(start))
		}
	})
}

func corsMiddleware(origins []string, next http.Handler) http.Handler {
	allowAll := len(origins) == 0
	allowed := make(map[string]bool, len(origins))
	for _, o := range origins {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (allowAll || allowed[origin]) {
			if allowAll {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Add("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// --- HTTP helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func parseID(r *http.Request, name string) (uint, error) {
	raw := r.PathValue(name)
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return uint(n), nil
}

func pageParams(r *http.Request) (int, int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	per, _ := strconv.Atoi(r.URL.Query().Get("per"))
	return storage.NormalizePage(page, per)
}

// parseTimeParam accepts RFC3339 or a plain date (interpreted as UTC midnight).
func parseTimeParam(v string) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		u := t.UTC()
		return &u, nil
	}
	if t, err := time.Parse("2006-01-02", v); err == nil {
		u := t.UTC()
		return &u, nil
	}
	return nil, fmt.Errorf("invalid time %q (use RFC3339 or 2006-01-02)", v)
}

func boolParam(r *http.Request, name string) *bool {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return nil
	}
	return &v
}

func uintParam(r *http.Request, name string) *uint {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || n == 0 {
		return nil
	}
	v := uint(n)
	return &v
}

func listResponse(items any, total int64, page, per int) map[string]any {
	return map[string]any{"items": items, "total": total, "page": page, "per": per}
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, storage.ErrDuplicate):
		return http.StatusConflict
	case errors.Is(err, storage.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, blob.ErrTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, storage.ErrConflict):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

// --- JSON projections ---

func appJSON(a *storage.App) map[string]any {
	tags := []string{}
	if a.Tags != "" {
		_ = json.Unmarshal([]byte(a.Tags), &tags)
	}
	return map[string]any{
		"id":                  a.ID,
		"slug":                a.Slug,
		"name":                a.Name,
		"description":         a.Description,
		"server":              a.Server,
		"tags":                tags,
		"enabled":             a.Enabled,
		"heartbeatTimeoutSec": a.HeartbeatTimeoutSec,
		"retentionMaxCount":   a.RetentionMaxCount,
		"retentionMaxAgeDays": a.RetentionMaxAgeDays,
		"expectedBackupHours": a.ExpectedBackupHours,
		"createdAt":           a.CreatedAt,
		"updatedAt":           a.UpdatedAt,
	}
}

func backupJSON(b *storage.Backup) map[string]any {
	meta := map[string]any{}
	if b.Metadata != "" {
		_ = json.Unmarshal([]byte(b.Metadata), &meta)
	}
	return map[string]any{
		"id":             b.ID,
		"appId":          b.AppID,
		"kind":           b.Kind,
		"filename":       b.Filename,
		"size":           b.Size,
		"sha256":         b.SHA256,
		"storageBackend": b.StorageBackend,
		"source":         b.Source,
		"note":           b.Note,
		"metadata":       meta,
		"createdAt":      b.CreatedAt,
		"downloadUrl":    fmt.Sprintf("/api/backups/%d/download", b.ID),
		"apiDownloadUrl": fmt.Sprintf("/api/v1/backups/%d/download", b.ID),
	}
}

func probeJSON(p *storage.Probe) map[string]any {
	var appID any
	if p.AppID != nil {
		appID = *p.AppID
	}
	return map[string]any{
		"id":                  p.ID,
		"appId":               appID,
		"name":                p.Name,
		"kind":                p.Kind,
		"target":              p.Target,
		"method":              p.Method,
		"expectedStatus":      p.ExpectedStatus,
		"timeoutMs":           p.TimeoutMs,
		"intervalSec":         p.IntervalSec,
		"failureThreshold":    p.FailureThreshold,
		"enabled":             p.Enabled,
		"status":              p.Status,
		"consecutiveFailures": p.ConsecutiveFailures,
		"lastCheckedAt":       p.LastCheckedAt,
		"lastOkAt":            p.LastOKAt,
		"lastError":           p.LastError,
		"lastLatencyMs":       p.LastLatencyMs,
		"nextCheckAt":         p.NextCheckAt,
		"createdAt":           p.CreatedAt,
		"updatedAt":           p.UpdatedAt,
	}
}

func heartbeatJSON(h *storage.Heartbeat) map[string]any {
	return map[string]any{
		"id":          h.ID,
		"appId":       h.AppID,
		"instance":    h.Instance,
		"name":        h.Name,
		"hostname":    h.Hostname,
		"version":     h.Version,
		"status":      h.Status,
		"message":     h.Message,
		"metadata":    rawJSON(h.Metadata),
		"lastSeen":    h.LastSeen,
		"firstSeenAt": h.FirstSeenAt,
	}
}

func eventJSON(e *storage.Event) map[string]any {
	return map[string]any{
		"id":           e.ID,
		"appId":        e.AppID,
		"hostId":       e.HostID,
		"probeId":      e.ProbeID,
		"kind":         e.Kind,
		"severity":     e.Severity,
		"title":        e.Title,
		"message":      e.Message,
		"acknowledged": e.Acknowledged,
		"createdAt":    e.CreatedAt,
	}
}

func rawJSON(s string) any {
	if s == "" {
		return map[string]any{}
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return s
	}
	return v
}
