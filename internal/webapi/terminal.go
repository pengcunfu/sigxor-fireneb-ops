package webapi

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

// Browser SSH terminal. The admin UI opens a WebSocket, the platform dials the
// host with its saved credentials, requests a PTY and proxies bytes both ways.
// Authentication uses the session cookie because browsers cannot set an
// Authorization header on a WebSocket handshake.
var terminalUpgrader = websocket.Upgrader{
	ReadBufferSize:  32 * 1024,
	WriteBufferSize: 32 * 1024,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		return err == nil && u.Host == r.Host
	},
}

func (s *Server) hostTerminal(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	host, err := s.cfg.Hosts.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "服务器不存在")
		return
	}
	if host.SSHHost == "" {
		writeError(w, http.StatusBadRequest, "该服务器未登记 SSH 信息")
		return
	}
	password, err := s.secrets.Open(host.SSHPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "解密 SSH 密码失败，jwt_secret 可能已更换")
		return
	}
	privateKey, err := s.secrets.Open(host.SSHPrivateKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "解密 SSH 私钥失败，jwt_secret 可能已更换")
		return
	}
	auths, err := sshAuthMethods(password, privateKey)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cols := clampQueryInt(r, "cols", 120, 20, 400)
	rows := clampQueryInt(r, "rows", 32, 5, 200)

	ws, err := terminalUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(1 << 20)

	addr := net.JoinHostPort(host.SSHHost, strconv.Itoa(host.SSHPort))
	client, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User:            host.SSHUser,
		Auth:            auths,
		Timeout:         15 * time.Second,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		writeWSText(ws, "\r\nSSH 连接失败："+err.Error()+"\r\n")
		closeWS(ws)
		return
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		writeWSText(ws, "\r\n创建 SSH 会话失败："+err.Error()+"\r\n")
		closeWS(ws)
		return
	}
	defer session.Close()

	if err := session.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		writeWSText(ws, "\r\n请求 PTY 失败："+err.Error()+"\r\n")
		closeWS(ws)
		return
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		writeWSText(ws, "\r\n连接 stdin 失败："+err.Error()+"\r\n")
		closeWS(ws)
		return
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		writeWSText(ws, "\r\n连接 stdout 失败："+err.Error()+"\r\n")
		closeWS(ws)
		return
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		writeWSText(ws, "\r\n连接 stderr 失败："+err.Error()+"\r\n")
		closeWS(ws)
		return
	}
	if err := session.Shell(); err != nil {
		writeWSText(ws, "\r\n启动 shell 失败："+err.Error()+"\r\n")
		closeWS(ws)
		return
	}

	out := &wsWriter{ws: ws}
	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }

	go func() { _, _ = io.Copy(out, stdout); stop() }()
	go func() { _, _ = io.Copy(out, stderr); stop() }()
	go func() {
		defer stop()
		for {
			mt, data, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if mt == websocket.TextMessage {
				var ctl struct {
					Type string `json:"type"`
					Cols int    `json:"cols"`
					Rows int    `json:"rows"`
				}
				if json.Unmarshal(data, &ctl) == nil && ctl.Type == "resize" {
					if ctl.Cols > 0 && ctl.Rows > 0 {
						_ = session.WindowChange(ctl.Rows, ctl.Cols)
					}
					continue
				}
			}
			if _, err := stdin.Write(data); err != nil {
				return
			}
		}
	}()

	<-done
	_ = session.Close()
	_ = client.Close()
	closeWS(ws)
}

type wsWriter struct {
	mu sync.Mutex
	ws *websocket.Conn
}

func (w *wsWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ws.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func writeWSText(ws *websocket.Conn, msg string) {
	_ = ws.WriteMessage(websocket.TextMessage, []byte(msg))
}

func closeWS(ws *websocket.Conn) {
	_ = ws.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		time.Now().Add(time.Second))
}

func clampQueryInt(r *http.Request, key string, def, min, max int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil {
		return def
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
