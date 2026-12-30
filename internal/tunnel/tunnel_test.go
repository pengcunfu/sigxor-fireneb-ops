package tunnel_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"

	"SigxorOperations/internal/secret"
	"SigxorOperations/internal/storage"
	"SigxorOperations/internal/tunnel"
)

// TestTunnelForwardsAgentTraffic exercises the real x/crypto/ssh remote
// forwarding path: the manager asks a server to listen on a loopback port and
// the bytes arriving there must reach the local HTTP target.
func TestTunnelForwardsAgentTraffic(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })

	sshPort, stopSSH := startForwardingSSH(t)
	defer stopSSH()

	cipher := secret.New("test-secret")
	sealed, err := cipher.Seal("s3cret")
	if err != nil {
		t.Fatal(err)
	}
	hosts := storage.NewHostStore(db)
	host, err := hosts.Create("edge-1", "", "", 0, storage.HostSSH{
		Host: "127.0.0.1", Port: sshPort, User: "root", Password: sealed,
	})
	if err != nil {
		t.Fatal(err)
	}

	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" {
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			mt, payload, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.WriteMessage(mt, append([]byte("echo:"), payload...))
			return
		}
		_, _ = io.WriteString(w, "pong")
	}))
	defer local.Close()

	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	remotePort := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := tunnel.New(hosts, cipher, log)
	manager.RemotePort = remotePort
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := manager.Start(ctx, local.URL); err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if manager.ServerURL(host.ID) != "" {
			break
		}
		if time.Now().After(deadline) {
			state, msg := manager.Status(host.ID)
			t.Fatalf("tunnel did not become ready: state=%s err=%s", state, msg)
		}
		time.Sleep(20 * time.Millisecond)
	}

	url := manager.ServerURL(host.ID)
	if want := fmt.Sprintf("http://127.0.0.1:%d", remotePort); url != want {
		t.Fatalf("ServerURL = %q, want %q", url, want)
	}
	resp, err := http.Get(url + "/api/health")
	if err != nil {
		t.Fatalf("request through tunnel: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "pong" {
		t.Fatalf("body through tunnel = %q, want pong", body)
	}

	// WebSocket must also survive the raw TCP forwarding used by the agent.
	wsURL := "ws" + strings.TrimPrefix(url, "http") + "/ws"
	wsConn, wsResp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		status := ""
		if wsResp != nil {
			status = wsResp.Status
		}
		t.Fatalf("websocket through tunnel: %v %s", err, status)
	}
	defer wsConn.Close()
	if err := wsConn.WriteMessage(websocket.TextMessage, []byte("hi")); err != nil {
		t.Fatalf("ws write: %v", err)
	}
	_, echo, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("ws read: %v", err)
	}
	if string(echo) != "echo:hi" {
		t.Fatalf("ws echo = %q, want echo:hi", echo)
	}
}

// startForwardingSSH runs a minimal SSH server that supports tcpip-forward,
// which is exactly what the desktop app asks OpenSSH to do.
func startForwardingSSH(t *testing.T) (int, func()) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "root" && string(pass) == "s3cret" {
				return nil, nil
			}
			return nil, fmt.Errorf("access denied")
		},
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				sconn, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					_ = conn.Close()
					return
				}
				go func() {
					for newCh := range chans {
						_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
					}
				}()
				handleForwardRequests(sconn, reqs)
			}()
		}
	}()
	stop := func() {
		_ = ln.Close()
		<-done
	}
	return ln.Addr().(*net.TCPAddr).Port, stop
}

// handleForwardRequests implements the server side of OpenSSH's
// tcpip-forward global request.
func handleForwardRequests(sconn *ssh.ServerConn, reqs <-chan *ssh.Request) {
	for req := range reqs {
		if req.Type != "tcpip-forward" {
			_ = req.Reply(false, nil)
			continue
		}
		var payload struct {
			BindAddr string
			BindPort uint32
		}
		if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
			_ = req.Reply(false, nil)
			continue
		}
		addr := net.JoinHostPort(payload.BindAddr, strconv.Itoa(int(payload.BindPort)))
		listener, err := net.Listen("tcp", addr)
		if err != nil {
			_ = req.Reply(false, nil)
			continue
		}
		// A non-zero bind port needs no allocation payload.
		_ = req.Reply(true, nil)
		go func() {
			defer listener.Close()
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				go forwardToClient(sconn, conn, payload.BindAddr, payload.BindPort)
			}
		}()
	}
}

func forwardToClient(sconn *ssh.ServerConn, conn net.Conn, addr string, port uint32) {
	defer conn.Close()
	originHost, originPortStr, _ := net.SplitHostPort(conn.RemoteAddr().String())
	originPort, _ := strconv.Atoi(originPortStr)
	payload := ssh.Marshal(struct {
		Addr       string
		Port       uint32
		OriginAddr string
		OriginPort uint32
	}{addr, port, originHost, uint32(originPort)})
	ch, reqs, err := sconn.OpenChannel("forwarded-tcpip", payload)
	if err != nil {
		return
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	go func() { _, _ = io.Copy(ch, conn) }()
	_, _ = io.Copy(conn, ch)
}
