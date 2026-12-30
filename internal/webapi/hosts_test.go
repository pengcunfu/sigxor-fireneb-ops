package webapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"SigxorOperations/internal/agent"
	"SigxorOperations/internal/agentproto"
	"SigxorOperations/internal/storage"
)

// wsAgentReport opens the agent WebSocket, sends one report and returns the
// HTTP status of the handshake (401 for a bad key) plus the server ack.
func wsAgentReport(t *testing.T, tsURL, key string, report agentproto.Report) (int, agentproto.WSMessage) {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(tsURL, "http") + "/api/v1/agent/ws"
	header := http.Header{}
	if key != "" {
		header.Set("X-Agent-Key", key)
	}
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		return status, agentproto.WSMessage{}
	}
	defer conn.Close()

	var hello agentproto.WSMessage
	if err := conn.ReadJSON(&hello); err != nil {
		t.Fatalf("read hello_ack: %v", err)
	}
	if hello.Type != agentproto.WSHelloAck {
		t.Fatalf("first frame = %q, want hello_ack", hello.Type)
	}

	if err := conn.WriteJSON(agentproto.WSMessage{
		Type: agentproto.WSReport, ID: "test-report", Report: &report,
	}); err != nil {
		t.Fatalf("write report: %v", err)
	}
	for {
		var ack agentproto.WSMessage
		if err := conn.ReadJSON(&ack); err != nil {
			t.Fatalf("read ack: %v", err)
		}
		if ack.Type == agentproto.WSAck || ack.Type == agentproto.WSError {
			return http.StatusSwitchingProtocols, ack
		}
	}
}

// TestAgentReportFlow covers the whole agent round trip: create host, issue a
// key, report twice (offline → online transition), read it back through the
// admin endpoints, and confirm the offline sweeper fires.
func TestAgentReportFlow(t *testing.T) {
	h := newHarness(t)
	token := h.login()

	status, body := h.do("POST", "/api/hosts", token, map[string]any{
		"name": "web-1", "note": "测试机", "tags": []string{"prod"},
	})
	if status != 200 || body["name"] != "web-1" {
		t.Fatalf("create host: %d %v", status, body)
	}
	hostID := uint(body["id"].(float64))
	_ = hostID

	status, body = h.do("POST", "/api/hosts/1/keys", token, nil)
	if status != 200 || body["key"] == "" {
		t.Fatalf("create key: %d %v", status, body)
	}
	agentKey := body["key"].(string)

	report := agentproto.Report{
		MachineID: "mc-123", Hostname: "web-1.local", OS: "windows", OSVersion: "11",
		Arch: "amd64", AgentVersion: "0.1.0", PublicIP: "1.2.3.4",
		Snapshot: agentproto.Snapshot{
			CPUUsage: 12.5, CPUCores: 8, MemTotal: 16 << 30, MemUsed: 8 << 30,
			MemUsagePct: 50, NetRxBps: 1024, NetTxBps: 2048, UptimeSec: 3600,
			Disks: []agentproto.DiskUsage{{Mount: "C:\\", Total: 100, Used: 50, UsedPct: 50}},
		},
		Processes: []agentproto.ProcessSample{{PID: 100, Name: "nginx", CPUPercent: 3}},
		Services:  []agentproto.ServiceState{{Name: "nginx", IsActive: true, ActiveState: "active"}},
	}

	// The WebSocket handshake must reject missing or non-agent keys.
	if status, _ := wsAgentReport(t, h.ts.URL, "", report); status != 401 {
		t.Fatalf("unauthenticated report: %d", status)
	}
	if status, _ := wsAgentReport(t, h.ts.URL, "sxo_deadbeef", report); status != 401 {
		t.Fatalf("app key on agent endpoint: %d", status)
	}

	status, ack := wsAgentReport(t, h.ts.URL, agentKey, report)
	if status != 101 || ack.Ack == nil || !ack.Ack.OK || ack.Ack.Transition != "" {
		t.Fatalf("first report (unknown→online) must be quiet: %d %v", status, ack)
	}

	status, ack = wsAgentReport(t, h.ts.URL, agentKey, report)
	if status != 101 || ack.Ack == nil || !ack.Ack.OK || ack.Ack.Transition != "" {
		t.Fatalf("second report should be quiet: %d %v", status, ack)
	}

	// Admin views: detail with latest snapshot, history, processes, services.
	status, body = h.do("GET", "/api/hosts/1", token, nil)
	if status != 200 || body["status"] != storage.HostOnline || body["os"] != "windows" {
		t.Fatalf("get host: %d %v", status, body)
	}
	if _, ok := body["latestSnapshot"].(map[string]any); !ok {
		t.Fatalf("latest snapshot missing: %v", body)
	}

	status, body = h.do("GET", "/api/hosts/1/metrics/history?metric=cpu_usage", token, nil)
	if status != 200 {
		t.Fatalf("history: %d %v", status, body)
	}
	if pts := body["points"].([]any); len(pts) != 2 {
		t.Fatalf("history points = %d, want 2", len(pts))
	}

	status, body = h.do("GET", "/api/hosts/1/processes", token, nil)
	if status != 200 || body["items"].([]any)[0].(map[string]any)["name"] != "nginx" {
		t.Fatalf("processes: %d %v", status, body)
	}

	status, body = h.do("GET", "/api/hosts/1/services?state=active", token, nil)
	if status != 200 || body["items"].([]any)[0].(map[string]any)["name"] != "nginx" {
		t.Fatalf("services: %d %v", status, body)
	}

	status, body = h.do("GET", "/api/hosts?status=online", token, nil)
	if status != 200 || body["total"].(float64) != 1 {
		t.Fatalf("host list: %d %v", status, body)
	}
}

// TestHostOfflineSweeper verifies the sweeper flips stale hosts and emits one
// critical event, and that a later report recovers with a host_online event.
func TestHostOfflineSweeper(t *testing.T) {
	h := newHarness(t)
	token := h.login()

	_, body := h.do("POST", "/api/hosts", token, map[string]any{"name": "db-1"})
	hostID := uint(body["id"].(float64))
	_, body = h.do("POST", "/api/hosts/1/keys", token, nil)
	agentKey := body["key"].(string)

	report := agentproto.Report{
		MachineID: "mc-db1", Hostname: "db-1", OS: "linux",
		Snapshot: agentproto.Snapshot{CPUUsage: 1},
	}
	if status, ack := wsAgentReport(t, h.ts.URL, agentKey, report); status != 101 || ack.Ack == nil || !ack.Ack.OK {
		t.Fatalf("report failed: %d %v", status, ack)
	}

	// Rewind last_report_at so the host is past its threshold.
	if err := h.cfg.Hosts.Update(hostID, storage.HostUpdate{OfflineAfterSec: ptrInt(30)}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Add(-2 * time.Minute)
	if err := h.db.Model(&storage.Host{}).Where("id = ?", hostID).Update("last_report_at", old).Error; err != nil {
		t.Fatal(err)
	}

	sweeper := &agent.Sweeper{Hosts: h.cfg.Hosts, Log: testLogger()}
	sweeper.Scan()

	host, err := h.cfg.Hosts.Get(hostID)
	if err != nil {
		t.Fatal(err)
	}
	if host.Status != storage.HostOffline {
		t.Fatalf("status = %s, want offline", host.Status)
	}
	events, _, err := h.cfg.Events.ListPage(storage.EventFilter{Kind: storage.EventHostOffline})
	if err != nil || len(events) != 1 {
		t.Fatalf("offline events = %d err=%v", len(events), err)
	}

	// A fresh report flips the host back online and records the recovery.
	if status, ack := wsAgentReport(t, h.ts.URL, agentKey, report); status != 101 ||
		ack.Ack == nil || ack.Ack.Transition != storage.EventHostOnline {
		t.Fatalf("recover report: %d %v", status, ack)
	}
	host, _ = h.cfg.Hosts.Get(hostID)
	if host.Status != storage.HostOnline {
		t.Fatalf("status = %s, want online", host.Status)
	}
	events, _, _ = h.cfg.Events.ListPage(storage.EventFilter{Kind: storage.EventHostOnline})
	if len(events) != 1 {
		t.Fatalf("online events = %d, want 1", len(events))
	}
}

func ptrInt(v int) *int { return &v }

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// TestMetricRuleFiring verifies the engine: a breach below duration ticks
// stays quiet, reaching the threshold fires one event, and recovery resolves.
func TestMetricRuleFiring(t *testing.T) {
	h := newHarness(t)
	token := h.login()

	_, _ = h.do("POST", "/api/hosts", token, map[string]any{"name": "cpu-hot"})

	ticks := 2
	status, body := h.do("POST", "/api/metric-rules", token, map[string]any{
		"name": "CPU 过高", "hostId": nil, "metric": "cpu_usage",
		"operator": "gt", "threshold": 50, "durationTicks": ticks,
		"severity": "warning",
	})
	if status != 200 {
		t.Fatalf("create rule: %d %v", status, body)
	}

	snap := agentproto.Snapshot{CPUUsage: 80}
	// Tick 1: breach, below duration → no event.
	h.cfg.MetricEngine.Evaluate(1, &snap)
	events, _, _ := h.cfg.Events.ListPage(storage.EventFilter{Kind: storage.EventMetricFiring})
	if len(events) != 0 {
		t.Fatalf("premature firing, events = %d", len(events))
	}
	// Tick 2: fires.
	h.cfg.MetricEngine.Evaluate(1, &snap)
	events, _, _ = h.cfg.Events.ListPage(storage.EventFilter{Kind: storage.EventMetricFiring})
	if len(events) != 1 || events[0].Severity != storage.SeverityWarning {
		t.Fatalf("firing events = %d", len(events))
	}
	// Still firing stays quiet (no duplicate).
	h.cfg.MetricEngine.Evaluate(1, &snap)
	events, _, _ = h.cfg.Events.ListPage(storage.EventFilter{Kind: storage.EventMetricFiring})
	if len(events) != 1 {
		t.Fatalf("duplicate firing, events = %d", len(events))
	}
	// Recovery resolves.
	cool := agentproto.Snapshot{CPUUsage: 10}
	h.cfg.MetricEngine.Evaluate(1, &cool)
	events, _, _ = h.cfg.Events.ListPage(storage.EventFilter{Kind: storage.EventMetricResolved})
	if len(events) != 1 {
		t.Fatalf("resolved events = %d, want 1", len(events))
	}
}

// TestCreateHostWithSSH checks that SSH info is accepted at creation, sealed
// before storage, and never echoed back in plaintext.
func TestCreateHostWithSSH(t *testing.T) {
	h := newHarness(t)
	token := h.login()

	status, body := h.do("POST", "/api/hosts", token, map[string]any{
		"name": "ssh-1", "sshHost": "10.0.0.12", "sshPort": 2222,
		"sshUser": "root", "sshPassword": "s3cret",
	})
	if status != 200 {
		t.Fatalf("create host: %d %v", status, body)
	}
	if body["sshHost"] != "10.0.0.12" || body["sshUser"] != "root" {
		t.Fatalf("ssh fields not echoed correctly: %v", body)
	}
	if body["sshPort"] != float64(2222) || body["hasSshPassword"] != true || body["hasSshPrivateKey"] != false {
		t.Fatalf("ssh metadata = %v", body)
	}
	if _, ok := body["sshPassword"]; ok {
		t.Fatalf("ssh password must not be returned: %v", body)
	}

	var row storage.Host
	if err := h.db.First(&row, uint(body["id"].(float64))).Error; err != nil {
		t.Fatal(err)
	}
	if row.SSHPassword == "s3cret" || !strings.HasPrefix(row.SSHPassword, "v1:") {
		t.Fatalf("password not sealed: %q", row.SSHPassword)
	}

	// A partial SSH block is rejected.
	status, _ = h.do("POST", "/api/hosts", token, map[string]any{
		"name": "ssh-2", "sshHost": "10.0.0.13", "sshUser": "root",
	})
	if status != 400 {
		t.Fatalf("missing credentials must be rejected, got %d", status)
	}

	// Omitting SSH entirely stays valid for agent-only hosts.
	status, _ = h.do("POST", "/api/hosts", token, map[string]any{"name": "agent-only"})
	if status != 200 {
		t.Fatalf("agent-only host create = %d", status)
	}
}
