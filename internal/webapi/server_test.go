package webapi_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"SigxorOperations/internal/blob"
	"SigxorOperations/internal/metricalert"
	"SigxorOperations/internal/probe"
	"SigxorOperations/internal/storage"
	"SigxorOperations/internal/webapi"
	"gorm.io/gorm"
)

type harness struct {
	t   *testing.T
	ts  *httptest.Server
	cfg webapi.Config
	db  *gorm.DB
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	manager := blob.NewManager(blob.Config{
		Backend:  "local",
		LocalDir: filepath.Join(dir, "blobs"),
		TempDir:  filepath.Join(dir, "tmp"),
	})
	if msg := manager.Error(); msg != "" {
		t.Fatalf("storage manager: %s", msg)
	}
	return newHarnessWith(t, manager)
}

// newHarnessWith lets a test swap the storage backend while keeping the real
// SQLite stores.
func newHarnessWith(t *testing.T, blobs webapi.BlobStore) *harness {
	t.Helper()
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })

	cfg := webapi.Config{
		Version:        "test",
		Users:          storage.NewAdminStore(db),
		Apps:           storage.NewAppStore(db),
		Keys:           storage.NewAPIKeyStore(db),
		Backups:        storage.NewBackupStore(db),
		Pending:        storage.NewPendingUploadStore(db),
		Probes:         storage.NewProbeStore(db),
		Heartbeats:     storage.NewHeartbeatStore(db),
		Events:         storage.NewEventStore(db),
		Settings:       storage.NewSettingStore(db),
		Hosts:          storage.NewHostStore(db),
		AgentKeys:      storage.NewAgentKeyStore(db),
		MetricRules:    storage.NewMetricRuleStore(db),
		Licenses:       storage.NewLicenseStore(db),
		Blobs:          blobs,
		Runner:         probe.NewRunner(storage.NewProbeStore(db), 2, 1, slog.Default()),
		JWTSecret:      "test-secret",
		MaxUploadBytes: 1 << 20,
		DataDir:        dir,
		Defaults:       webapi.Defaults{RetentionCount: 20, RetentionDays: 30, HeartbeatTimeoutSec: 180, ProbeTimeoutMs: 3000},
	}
	if _, err := cfg.Users.Create("admin", "password123", "管理员"); err != nil {
		t.Fatal(err)
	}
	// Wire the metric engine to the same stores as the API config.
	cfg.MetricEngine = &metricalert.Engine{
		Rules:  cfg.MetricRules,
		Hosts:  cfg.Hosts,
		Events: cfg.Events,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	ts := httptest.NewServer(webapi.New(cfg).Handler())
	t.Cleanup(ts.Close)
	return &harness{t: t, ts: ts, cfg: cfg, db: db}
}

func (h *harness) do(method, path, token string, body any) (int, map[string]any) {
	h.t.Helper()
	if token != "" && strings.HasPrefix(token, "sxo_") {
		return h.doWithHeader(method, path, "X-API-Key", token, body)
	}
	return h.doWithHeader(method, path, "Authorization", "Bearer "+token, body)
}

func (h *harness) doWithHeader(method, path, header, value string, body any) (int, map[string]any) {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			h.t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.ts.URL+path, rdr)
	if err != nil {
		h.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if value != "" {
		req.Header.Set(header, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

func (h *harness) login() string {
	h.t.Helper()
	status, body := h.do("POST", "/api/auth/login", "", map[string]string{
		"username": "admin", "password": "password123",
	})
	if status != http.StatusOK {
		h.t.Fatalf("login status = %d (%v)", status, body)
	}
	return body["token"].(string)
}

func (h *harness) createApp(token, slug string) uint {
	h.t.Helper()
	status, body := h.do("POST", "/api/apps", token, map[string]any{
		"slug": slug, "name": "应用 " + slug, "server": "test-server",
	})
	if status != http.StatusCreated {
		h.t.Fatalf("create app status = %d (%v)", status, body)
	}
	return uint(body["id"].(float64))
}

func (h *harness) createKey(token string, appID uint) string {
	h.t.Helper()
	status, body := h.do("POST", "/api/apps/"+itoa(appID)+"/keys", token, map[string]string{"name": "test"})
	if status != http.StatusCreated {
		h.t.Fatalf("create key status = %d (%v)", status, body)
	}
	return body["key"].(string)
}

func (h *harness) upload(key string, fields map[string]string, filename string, data []byte) (int, map[string]any) {
	h.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		h.t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = mw.Close()

	req, err := http.NewRequest("POST", h.ts.URL+"/api/v1/backups", &buf)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-API-Key", key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (h *harness) download(path, token, key string, headers map[string]string) (*http.Response, []byte) {
	h.t.Helper()
	req, err := http.NewRequest("GET", h.ts.URL+path, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func TestLoginAndAuthGuards(t *testing.T) {
	h := newHarness(t)
	if status, _ := h.do("POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "wrong"}); status != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d", status)
	}
	token := h.login()
	status, me := h.do("GET", "/api/me", token, nil)
	if status != http.StatusOK || me["username"] != "admin" {
		t.Fatalf("me = %d %v", status, me)
	}
	if status, _ := h.do("GET", "/api/apps", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated apps status = %d", status)
	}
	if status, _ := h.do("GET", "/api/v1/app", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("missing api key status = %d", status)
	}
}

func TestDesktopLogin(t *testing.T) {
	h := newHarness(t)
	if status, _ := h.do("POST", "/api/auth/desktop", "", map[string]string{"secret": "x"}); status != http.StatusNotFound {
		t.Fatalf("desktop login without desktop mode = %d", status)
	}

	h.cfg.Desktop = true
	h.cfg.DesktopSecret = "desktop-secret"
	ts := httptest.NewServer(webapi.New(h.cfg).Handler())
	t.Cleanup(ts.Close)

	post := func(secret string) (int, map[string]any) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"secret": secret})
		resp, err := http.Post(ts.URL+"/api/auth/desktop", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	if status, _ := post("wrong"); status != http.StatusUnauthorized {
		t.Fatalf("wrong desktop secret status = %d", status)
	}
	status, out := post("desktop-secret")
	if status != http.StatusOK {
		t.Fatalf("desktop login status = %d", status)
	}
	token, _ := out["token"].(string)
	if token == "" {
		t.Fatalf("desktop login returned no token: %v", out)
	}
	req, _ := http.NewRequest("GET", ts.URL+"/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("desktop token /api/me status = %d", resp.StatusCode)
	}
}

func TestAppCRUD(t *testing.T) {
	h := newHarness(t)
	token := h.login()
	status, body := h.do("POST", "/api/apps", token, map[string]any{
		"slug": "demo", "name": "演示应用", "server": "srv-1", "tags": []string{"a", "b"},
	})
	if status != http.StatusCreated || body["slug"] != "demo" || body["server"] != "srv-1" {
		t.Fatalf("create = %d %v", status, body)
	}
	if status, _ := h.do("POST", "/api/apps", token, map[string]any{"slug": "noserver", "name": "无服务器"}); status != http.StatusBadRequest {
		t.Fatalf("create without server = %d, want 400", status)
	}
	if status, _ := h.do("POST", "/api/apps", token, map[string]any{"slug": "demo", "name": "重复", "server": "srv-1"}); status != http.StatusConflict {
		t.Fatalf("duplicate status = %d", status)
	}
	appID := uint(body["id"].(float64))
	status, patched := h.do("PATCH", "/api/apps/"+itoa(appID), token, map[string]any{"name": "改名"})
	if status != http.StatusOK || patched["name"] != "改名" {
		t.Fatalf("patch = %d %v", status, patched)
	}
	if status, _ := h.do("DELETE", "/api/apps/"+itoa(appID), token, nil); status != http.StatusOK {
		t.Fatalf("archive status = %d", status)
	}
	_, got := h.do("GET", "/api/apps/"+itoa(appID), token, nil)
	if got["enabled"] != false {
		t.Fatalf("archived app enabled = %v", got["enabled"])
	}
}

func TestUploadDownloadIsolationAndRange(t *testing.T) {
	h := newHarness(t)
	token := h.login()
	// Exercise the runtime upload limit setting (not just the startup value).
	if status, _ := h.do("PUT", "/api/settings", token, map[string]string{"max_upload_bytes": "1024"}); status != http.StatusOK {
		t.Fatalf("set max upload = %d", status)
	}
	appA := h.createApp(token, "app-a")
	appB := h.createApp(token, "app-b")
	keyA := h.createKey(token, appA)
	keyB := h.createKey(token, appB)

	payload := []byte("mysqldump -- 内容\n")
	sum := sha256.Sum256(payload)
	status, up := h.upload(keyA, map[string]string{
		"kind": "mysql_dump", "note": "每日备份", "metadata": `{"db":"demo"}`,
	}, "备份.sql", payload)
	if status != http.StatusCreated {
		t.Fatalf("upload = %d %v", status, up)
	}
	if up["sha256"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha = %v", up["sha256"])
	}
	if up["storageBackend"] != "local" {
		t.Fatalf("storageBackend = %v", up["storageBackend"])
	}
	backupID := itoa(uint(up["id"].(float64)))

	// Moving the storage location is refused while backups exist.
	status, _ = h.do("PUT", "/api/storage/config", token, map[string]any{
		"backend": "local", "localDir": filepath.Join(h.cfg.DataDir, "moved-blobs"),
	})
	if status != http.StatusConflict {
		t.Fatalf("material storage change with backups = %d", status)
	}

	status, listed := h.do("GET", "/api/v1/backups", keyA, nil)
	if status != http.StatusOK || listed["total"].(float64) != 1 {
		t.Fatalf("list = %d %v", status, listed)
	}
	if status, _ := h.do("GET", "/api/v1/backups/"+backupID, keyB, nil); status != http.StatusNotFound {
		t.Fatalf("cross-app get status = %d", status)
	}
	resp, got := h.download("/api/v1/backups/"+backupID+"/download", "", keyA, nil)
	if resp.StatusCode != 200 || !bytes.Equal(got, payload) {
		t.Fatalf("download = %d (%d bytes)", resp.StatusCode, len(got))
	}
	if cd := resp.Header.Get("Content-Disposition"); cd == "" {
		t.Fatal("missing Content-Disposition")
	}
	rr, part := h.download("/api/v1/backups/"+backupID+"/download", "", keyA, map[string]string{"Range": "bytes=0-3"})
	if rr.StatusCode != http.StatusPartialContent || !bytes.Equal(part, payload[:4]) {
		t.Fatalf("range = %d %q", rr.StatusCode, part)
	}
	if _, admin := h.download("/api/backups/"+backupID+"/download", token, "", nil); !bytes.Equal(admin, payload) {
		t.Fatal("admin download mismatch")
	}

	big := bytes.Repeat([]byte("x"), 2048)
	if status, _ := h.upload(keyA, map[string]string{"kind": "file"}, "big.bin", big); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status = %d", status)
	}

	if status, _ := h.do("DELETE", "/api/v1/backups/"+backupID, keyA, nil); status != http.StatusOK {
		t.Fatalf("delete status = %d", status)
	}
	if resp, _ := h.download("/api/v1/backups/"+backupID+"/download", "", keyA, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("download after delete = %d", resp.StatusCode)
	}
}

func TestHeartbeatAndProbeCheck(t *testing.T) {
	h := newHarness(t)
	token := h.login()
	appID := h.createApp(token, "probe-app")
	key := h.createKey(token, appID)

	status, hb := h.do("POST", "/api/v1/heartbeat", key, map[string]any{"instance": "web-1", "status": "ok"})
	if status != http.StatusOK || hb["ok"] != true {
		t.Fatalf("heartbeat = %d %v", status, hb)
	}
	status, hb = h.do("POST", "/api/v1/heartbeat", key, map[string]any{"instance": "web-1", "status": "error", "message": "x"})
	if status != http.StatusOK || hb["transition"] != "instance_error" {
		t.Fatalf("error heartbeat = %d %v", status, hb)
	}

	status, created := h.do("POST", "/api/probes", token, map[string]any{
		"appId": appID, "name": "自身", "kind": "http", "target": h.ts.URL + "/api/health",
		"intervalSec": 300, "timeoutMs": 2000, "failureThreshold": 1,
	})
	if status != http.StatusCreated {
		t.Fatalf("create probe = %d %v", status, created)
	}
	probeID := itoa(uint(created["id"].(float64)))
	status, checked := h.do("POST", "/api/probes/"+probeID+"/check", token, nil)
	if status != http.StatusOK {
		t.Fatalf("check = %d %v", status, checked)
	}
	probeMap := checked["probe"].(map[string]any)
	if probeMap["status"] != "up" {
		t.Fatalf("probe status = %v", probeMap["status"])
	}

	status, bad := h.do("POST", "/api/probes", token, map[string]any{
		"appId": appID, "name": "拒绝连接", "kind": "tcp", "target": "127.0.0.1:1",
		"intervalSec": 300, "timeoutMs": 500, "failureThreshold": 1,
	})
	if status != http.StatusCreated {
		t.Fatalf("create bad probe = %d %v", status, bad)
	}
	badID := itoa(uint(bad["id"].(float64)))
	_, checked = h.do("POST", "/api/probes/"+badID+"/check", token, nil)
	if checked["probe"].(map[string]any)["status"] != "down" {
		t.Fatalf("bad probe status = %v", checked["probe"])
	}
	_, events := h.do("GET", "/api/events", token, nil)
	found := false
	for _, e := range events["items"].([]any) {
		if e.(map[string]any)["kind"] == "probe_down" {
			found = true
		}
	}
	if !found {
		t.Fatal("probe_down event not found")
	}
}

func TestSettingsValidation(t *testing.T) {
	h := newHarness(t)
	token := h.login()
	status, all := h.do("GET", "/api/settings", token, nil)
	if status != http.StatusOK || all["site_name"] == "" {
		t.Fatalf("settings = %d %v", status, all)
	}
	if status, _ := h.do("PUT", "/api/settings", token, map[string]string{"nope": "x"}); status != http.StatusBadRequest {
		t.Fatalf("unknown setting status = %d", status)
	}
	if status, _ := h.do("PUT", "/api/settings", token, map[string]string{"site_name": "我的备份中心"}); status != http.StatusOK {
		t.Fatalf("update setting status = %d", status)
	}
	_, all = h.do("GET", "/api/settings", token, nil)
	if all["site_name"] != "我的备份中心" {
		t.Fatalf("site_name = %v", all["site_name"])
	}
	if status, _ := h.do("POST", "/api/settings/test-webhook", token, nil); status != http.StatusBadRequest {
		t.Fatalf("webhook test without url = %d", status)
	}
	status, info := h.do("GET", "/api/storage", token, nil)
	if status != http.StatusOK || info["kind"] != "local" || info["presigned"] != false {
		t.Fatalf("storage info = %d %v", status, info)
	}
	status, result := h.do("POST", "/api/storage/test", token, nil)
	if status != http.StatusOK || result["ok"] != true || result["backend"] != "local" {
		t.Fatalf("storage test = %d %v", status, result)
	}
	if status, _ := h.do("PUT", "/api/settings", token, map[string]string{"max_upload_bytes": "0"}); status != http.StatusBadRequest {
		t.Fatalf("invalid max_upload_bytes = %d", status)
	}
}

func TestStorageConfigAPI(t *testing.T) {
	h := newHarness(t)
	token := h.login()
	status, view := h.do("GET", "/api/storage/config", token, nil)
	if status != http.StatusOK || view["backend"] != "local" {
		t.Fatalf("storage config = %d %v", status, view)
	}
	localDir := view["localDir"].(string)
	cosView := view["cos"].(map[string]any)
	if cosView["secretKeySet"] != false {
		t.Fatalf("secretKeySet = %v", cosView["secretKeySet"])
	}

	// Incomplete COS config is rejected.
	status, _ = h.do("PUT", "/api/storage/config", token, map[string]any{
		"backend": "cos",
		"cos":     map[string]any{"region": "ap-guangzhou"},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid cos config = %d", status)
	}

	// Valid config builds a client without any network call.
	status, resp := h.do("PUT", "/api/storage/config", token, map[string]any{
		"backend": "cos",
		"cos": map[string]any{
			"secretId": "AKIDtest", "secretKey": "secret-test",
			"bucket": "sigxoroperations-1250000000", "region": "ap-guangzhou",
			"prefix": "SigxorOperations/", "presignTtlSeconds": 300,
		},
	})
	if status != http.StatusOK || resp["info"].(map[string]any)["kind"] != "cos" {
		t.Fatalf("save cos = %d %v", status, resp)
	}

	// The secret is masked on read, but a subsequent save without it keeps it.
	status, view = h.do("GET", "/api/storage/config", token, nil)
	if status != http.StatusOK {
		t.Fatalf("get after cos = %d", status)
	}
	cosView = view["cos"].(map[string]any)
	if cosView["secretKey"] != "" || cosView["secretKeySet"] != true {
		t.Fatalf("masked secret = %v", cosView)
	}
	status, _ = h.do("PUT", "/api/storage/config", token, map[string]any{
		"backend": "cos",
		"cos": map[string]any{
			"secretId": "AKIDtest", "secretKey": "",
			"bucket": "sigxoroperations-1250000000", "region": "ap-guangzhou",
			"prefix": "SigxorOperations/", "presignTtlSeconds": 600,
		},
	})
	if status != http.StatusOK {
		t.Fatalf("save cos without new secret = %d", status)
	}

	// Switch back so the harness leaves a usable local backend.
	status, _ = h.do("PUT", "/api/storage/config", token, map[string]any{
		"backend": "local", "localDir": localDir,
	})
	if status != http.StatusOK {
		t.Fatalf("switch back to local = %d", status)
	}
}

func itoa(n uint) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func TestPresignRequiresDirectCapableBackend(t *testing.T) {
	h := newHarness(t)
	token := h.login()
	appID := h.createApp(token, "direct-app")
	key := h.createKey(token, appID)

	status, info := h.do("GET", "/api/storage", token, nil)
	if status != http.StatusOK || info["directUpload"] != false {
		t.Fatalf("storage info = %d %v", status, info)
	}

	status, body := h.do("POST", "/api/v1/backups/presign", key, map[string]any{
		"filename": "order.sql.gz", "kind": "mysql_dump", "size": 1024,
	})
	if status != http.StatusNotImplemented {
		t.Fatalf("presign on local = %d %v", status, body)
	}

	status, _ = h.do("POST", "/api/v1/backups/complete", key, map[string]any{"key": "nope"})
	if status != http.StatusNotFound {
		t.Fatalf("complete unknown session = %d", status)
	}

	if status, _ := h.do("POST", "/api/backups/presign", token, map[string]any{"size": 1}); status != http.StatusBadRequest {
		t.Fatalf("admin presign without appId = %d", status)
	}
}

func TestDocsAndSPA(t *testing.T) {
	h := newHarness(t)

	for _, name := range []string{"README.md", "API.md"} {
		status, raw := h.getRaw("/api/docs/" + name)
		if status != http.StatusOK {
			t.Fatalf("GET /api/docs/%s = %d", name, status)
		}
		if !strings.Contains(raw, "# ") {
			t.Fatalf("GET /api/docs/%s did not return markdown", name)
		}
	}
	if status, _ := h.getRaw("/api/docs/secret.md"); status != http.StatusNotFound {
		t.Fatalf("unknown doc status = %d", status)
	}

	status, page := h.getRaw("/")
	if status != http.StatusOK || !strings.Contains(page, `id="app"`) {
		t.Fatalf("SPA index = %d, body starts %q", status, page[:min(len(page), 80)])
	}
	status, page = h.getRaw("/docs/api")
	if status != http.StatusOK || !strings.Contains(page, `id="app"`) {
		t.Fatalf("SPA fallback for /docs/api = %d", status)
	}
}

func (h *harness) getRaw(path string) (int, string) {
	h.t.Helper()
	resp, err := http.Get(h.ts.URL + path)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}
