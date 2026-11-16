package webapi_test

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// fakeSSHServer accepts one password and fakes a Linux systemd host so the
// whole install flow can be exercised without a real server.
type fakeSSHServer struct {
	mu    sync.Mutex
	files map[string]string
	cmds  []string
}

func startFakeSSH(t *testing.T) (*fakeSSHServer, int) {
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
	f := &fakeSSHServer{files: map[string]string{}}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(conn, cfg)
		}
	}()
	return f, ln.Addr().(*net.TCPAddr).Port
}

func (f *fakeSSHServer) serve(conn net.Conn, cfg *ssh.ServerConfig) {
	sconn, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sconn.Close()
	go ssh.DiscardRequests(reqs)
	for newCh := range chans {
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		ch, requests, err := newCh.Accept()
		if err != nil {
			continue
		}
		go f.handleSession(ch, requests)
	}
}

func (f *fakeSSHServer) handleSession(ch ssh.Channel, requests <-chan *ssh.Request) {
	defer ch.Close()
	for req := range requests {
		switch req.Type {
		case "pty-req", "window-change":
			_ = req.Reply(true, nil)
		case "shell":
			_ = req.Reply(true, nil)
			_, _ = ch.Write([]byte("fake-shell$ "))
			buf := make([]byte, 4096)
			for {
				n, err := ch.Read(buf)
				if n > 0 {
					_, _ = ch.Write(buf[:n])
				}
				if err != nil {
					return
				}
			}
		case "exec":
			var payload struct{ Command string }
			if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
				_ = req.Reply(false, nil)
				return
			}
			_ = req.Reply(true, nil)
			cmd := payload.Command
			f.mu.Lock()
			f.cmds = append(f.cmds, cmd)
			f.mu.Unlock()

			if strings.Contains(cmd, "mv -f ") {
				fields := strings.Fields(cmd)
				for i := 0; i+3 < len(fields); i++ {
					if fields[i] == "mv" && fields[i+1] == "-f" {
						src, dst := fields[i+2], fields[i+3]
						f.mu.Lock()
						if data, ok := f.files[src]; ok {
							f.files[dst] = data
							delete(f.files, src)
						}
						f.mu.Unlock()
						f.exit(ch, 0)
						return
					}
				}
			}

			if i := strings.Index(cmd, "tee "); i >= 0 {
				dst := strings.TrimSpace(strings.SplitN(cmd[i+4:], " ", 2)[0])
				data, _ := io.ReadAll(ch)
				f.mu.Lock()
				f.files[dst] = string(data)
				f.mu.Unlock()
				f.exit(ch, 0)
				return
			}

			out := ""
			switch {
			case cmd == "uname -s":
				out = "Linux\n"
			case cmd == "uname -m":
				out = "x86_64\n"
			case cmd == "command -v systemctl":
				out = "/usr/bin/systemctl\n"
			case cmd == "id -u":
				out = "0\n"
			case strings.Contains(cmd, "systemctl is-active"):
				out = "active\n"
			}
			_, _ = ch.Write([]byte(out))
			f.exit(ch, 0)
			return
		default:
			_ = req.Reply(false, nil)
		}
	}
}

func (f *fakeSSHServer) exit(ch ssh.Channel, code uint32) {
	_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{code}))
}

func (f *fakeSSHServer) file(path string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.files[path]
}

func TestInstallAgentOverSSH(t *testing.T) {
	h := newHarness(t)
	token := h.login()
	fake, port := startFakeSSH(t)

	updatesDir := filepath.Join(h.cfg.DataDir, "updates")
	if err := os.MkdirAll(updatesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const binaryName = "fireneb-ops-agent-1.0.0-linux-amd64"
	if err := os.WriteFile(filepath.Join(updatesDir, binaryName), []byte("FAKEBIN"), 0o644); err != nil {
		t.Fatal(err)
	}

	status, body := h.do("POST", "/api/hosts", token, map[string]any{
		"name": "ssh-install", "sshHost": "127.0.0.1", "sshPort": port,
		"sshUser": "root", "sshPassword": "s3cret",
	})
	if status != 200 {
		t.Fatalf("create host: %d %v", status, body)
	}
	hostID := uint(body["id"].(float64))

	status, res := h.do("POST", fmt.Sprintf("/api/hosts/%d/install-agent", hostID), token, map[string]any{
		"serverUrl": "http://ops.example.com",
	})
	if status != 200 || res["ok"] != true {
		t.Fatalf("install: %d %v", status, res)
	}
	if res["filename"] != binaryName || res["service"] != "fireneb-ops-agent" {
		t.Fatalf("install result = %v", res)
	}
	steps, _ := res["steps"].([]any)
	if len(steps) < 6 {
		t.Fatalf("steps = %v", res["steps"])
	}

	if got := fake.file("/usr/local/bin/fireneb-ops-agent"); got != "FAKEBIN" {
		t.Fatalf("binary = %q", got)
	}
	cfg := fake.file("/etc/fireneb-ops-agent/agent.yaml")
	if !strings.Contains(cfg, "server_url: http://ops.example.com") ||
		!strings.Contains(cfg, "agent_key: agk_") ||
		!strings.Contains(cfg, "id_file: /var/lib/fireneb-ops-agent/agent.id") {
		t.Fatalf("agent.yaml = %q", cfg)
	}
	unit := fake.file("/etc/systemd/system/fireneb-ops-agent.service")
	if !strings.Contains(unit, "ExecStart=/usr/local/bin/fireneb-ops-agent -c /etc/fireneb-ops-agent/agent.yaml") {
		t.Fatalf("unit = %q", unit)
	}

	// A host without SSH info must be rejected before any connection attempt.
	status, _ = h.do("POST", "/api/hosts", token, map[string]any{"name": "no-ssh"})
	if status != 200 {
		t.Fatalf("create host without ssh: %d", status)
	}
	status, _ = h.do("POST", "/api/hosts/2/install-agent", token, map[string]any{})
	if status != 400 {
		t.Fatalf("install without ssh info = %d, want 400", status)
	}
}
