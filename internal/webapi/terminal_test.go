package webapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestHostTerminalWebSocket(t *testing.T) {
	h := newHarness(t)
	token := h.login()
	_, sshPort := startFakeSSH(t)

	status, body := h.do("POST", "/api/hosts", token, map[string]any{
		"name": "term-1", "sshHost": "127.0.0.1", "sshPort": sshPort,
		"sshUser": "root", "sshPassword": "s3cret",
	})
	if status != 200 {
		t.Fatalf("create host: %d %v", status, body)
	}
	hostID := uint(body["id"].(float64))
	wsURL := "ws" + strings.TrimPrefix(h.ts.URL, "http") +
		fmt.Sprintf("/api/hosts/%d/terminal?cols=100&rows=30", hostID)

	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	if _, resp, err := dialer.Dial(wsURL, nil); err == nil {
		t.Fatalf("terminal without session must be rejected, status = %v", resp)
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("terminal without session = %v, %v", resp, err)
	}

	header := http.Header{"Cookie": {"dbk_token=" + token}}
	conn, resp, err := dialer.Dial(wsURL, header)
	if err != nil {
		t.Fatalf("dial: %v (status %v)", err, resp)
	}
	defer conn.Close()

	readUntil := func(want string) {
		t.Helper()
		var got strings.Builder
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			mt, data, err := conn.ReadMessage()
			if err != nil {
				t.Fatalf("read: %v (got %q)", err, got.String())
			}
			if mt != websocket.BinaryMessage {
				t.Fatalf("message type = %d, want binary", mt)
			}
			got.Write(data)
			if strings.Contains(got.String(), want) {
				return
			}
		}
		t.Fatalf("did not receive %q, got %q", want, got.String())
	}

	readUntil("fake-shell$ ")
	if err := conn.WriteMessage(websocket.TextMessage, []byte("echo hi\n")); err != nil {
		t.Fatalf("write input: %v", err)
	}
	readUntil("echo hi")

	if err := conn.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"resize","cols":120,"rows":40}`)); err != nil {
		t.Fatalf("write resize: %v", err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("pwd\n")); err != nil {
		t.Fatalf("write after resize: %v", err)
	}
	readUntil("pwd")
}
