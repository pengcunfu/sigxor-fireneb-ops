package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"SigxorOperations/internal/agentproto"
)

func TestToAgentWSURL(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:8095":           "ws://127.0.0.1:8095/api/v1/agent/ws",
		"https://ops.example.com":         "wss://ops.example.com/api/v1/agent/ws",
		"https://ops.example.com/prefix/": "wss://ops.example.com/prefix/api/v1/agent/ws",
		"ws://10.0.0.5:9000":              "ws://10.0.0.5:9000/api/v1/agent/ws",
	}
	for in, want := range cases {
		got, err := toAgentWSURL(in)
		if err != nil || got != want {
			t.Errorf("toAgentWSURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := toAgentWSURL("ftp://ops.example.com"); err == nil {
		t.Fatal("ftp URL should be rejected")
	}
}

func TestWSReporterReport(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	got := make(chan agentproto.Report, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Key") != "agk_test" {
			http.Error(w, "missing key", http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		var hello agentproto.WSMessage
		if err := conn.ReadJSON(&hello); err != nil {
			return
		}
		if hello.Type != agentproto.WSHello {
			http.Error(w, "expected hello", http.StatusBadRequest)
			return
		}
		_ = conn.WriteJSON(agentproto.WSMessage{
			Type: agentproto.WSHelloAck, Ack: &agentproto.Ack{OK: true, HostID: 7},
		})

		var msg agentproto.WSMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		if msg.Type == agentproto.WSReport && msg.Report != nil {
			got <- *msg.Report
		}
		_ = conn.WriteJSON(agentproto.WSMessage{
			Type: agentproto.WSAck, ID: msg.ID,
			Ack: &agentproto.Ack{OK: true, HostID: 7, Status: "online"},
		})
	}))
	defer srv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rep, err := newWSReporter(srv.URL, "agk_test", agentproto.Hello{MachineID: "mc-1"}, log)
	if err != nil {
		t.Fatal(err)
	}
	defer rep.Close()

	report := agentproto.Report{
		MachineID: "mc-1", Hostname: "web-1",
		Snapshot: agentproto.Snapshot{CPUUsage: 12.5, MemUsagePct: 40},
	}
	if err := rep.Report(&report); err != nil {
		t.Fatalf("report: %v", err)
	}

	select {
	case gotReport := <-got:
		if gotReport.MachineID != "mc-1" || gotReport.Snapshot.CPUUsage != 12.5 {
			t.Fatalf("server received %+v", gotReport)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive the report")
	}
}

func TestWSReporterRejectsBadKey(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Key") != "agk_good" {
			http.Error(w, "bad key", http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err == nil {
			_ = conn.Close()
		}
	}))
	defer srv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rep, err := newWSReporter(srv.URL, "agk_bad", agentproto.Hello{MachineID: "mc-1"}, log)
	if err != nil {
		t.Fatal(err)
	}
	defer rep.Close()

	err = rep.Report(&agentproto.Report{MachineID: "mc-1"})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("report with bad key = %v, want a 401 handshake error", err)
	}
}
