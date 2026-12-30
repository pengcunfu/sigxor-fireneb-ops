package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"SigxorOperations/internal/agentproto"
)

const (
	agentWSReadWait   = 90 * time.Second
	agentWSWriteWait  = 15 * time.Second
	agentWSAckWait    = 20 * time.Second
	agentWSMaxMessage = 4 << 20
)

type ackResult struct {
	ack agentproto.Ack
	err error
}

// wsReporter keeps one WebSocket open to the platform and sends each report
// over it. The platform replies with an ack per report; a dropped connection
// is re-established on the next report tick.
type wsReporter struct {
	url    string
	key    string
	hello  agentproto.Hello
	log    *slog.Logger
	dialer websocket.Dialer

	mu      sync.Mutex
	conn    *websocket.Conn
	pending map[string]chan ackResult
	closed  bool
}

func newWSReporter(serverURL, key string, hello agentproto.Hello, log *slog.Logger) (*wsReporter, error) {
	wsURL, err := toAgentWSURL(serverURL)
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	return &wsReporter{
		url:   wsURL,
		key:   key,
		hello: hello,
		log:   log,
		dialer: websocket.Dialer{
			HandshakeTimeout:  15 * time.Second,
			Proxy:             http.ProxyFromEnvironment,
			EnableCompression: true,
		},
		pending: make(map[string]chan ackResult),
	}, nil
}

// toAgentWSURL turns the configured http(s) base URL into the agent socket.
// A path prefix is preserved so deployments behind a subpath keep working.
func toAgentWSURL(serverURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(serverURL))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("server_url 无效: %q", serverURL)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("server_url 必须使用 http 或 https: %q", serverURL)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/v1/agent/ws"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func (r *wsReporter) Report(rep *agentproto.Report) error {
	if rep == nil {
		return errors.New("report 不能为空")
	}
	conn, err := r.ensureConn()
	if err != nil {
		return err
	}

	id := randomMessageID()
	ch := make(chan ackResult, 1)
	r.mu.Lock()
	if r.conn != conn {
		r.mu.Unlock()
		return errors.New("连接已重建，请重试")
	}
	r.pending[id] = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.pending, id)
		r.mu.Unlock()
	}()

	if err := r.writeJSON(conn, agentproto.WSMessage{
		Type:   agentproto.WSReport,
		ID:     id,
		Report: rep,
	}); err != nil {
		r.drop(conn, err)
		return err
	}

	select {
	case res := <-ch:
		if res.err != nil {
			return res.err
		}
		if !res.ack.OK {
			return fmt.Errorf("服务端拒绝上报: %s", res.ack.Error)
		}
		return nil
	case <-time.After(agentWSAckWait):
		r.drop(conn, errors.New("等待服务端确认超时"))
		return errors.New("等待服务端确认超时")
	}
}

// Close gracefully closes the socket. Safe to call more than once.
func (r *wsReporter) Close() {
	r.mu.Lock()
	r.closed = true
	conn := r.conn
	r.conn = nil
	pending := r.pending
	r.pending = make(map[string]chan ackResult)
	r.mu.Unlock()

	if conn != nil {
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(time.Second))
		_ = conn.Close()
	}
	failPending(pending, errors.New("agent 已停止"))
}

func (r *wsReporter) ensureConn() (*websocket.Conn, error) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, errors.New("reporter 已关闭")
	}
	if r.conn != nil {
		conn := r.conn
		r.mu.Unlock()
		return conn, nil
	}
	r.mu.Unlock()

	conn, err := r.dial()
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		_ = conn.Close()
		return nil, errors.New("reporter 已关闭")
	}
	if r.conn != nil {
		// Another call connected first; keep the established socket.
		existing := r.conn
		r.mu.Unlock()
		_ = conn.Close()
		return existing, nil
	}
	r.conn = conn
	r.mu.Unlock()

	go r.readLoop(conn)

	if err := r.writeJSON(conn, agentproto.WSMessage{
		Type:  agentproto.WSHello,
		ID:    randomMessageID(),
		Hello: &r.hello,
	}); err != nil {
		r.drop(conn, err)
		return nil, err
	}
	r.log.Info("agent websocket connected", "url", r.url)
	return conn, nil
}

func (r *wsReporter) dial() (*websocket.Conn, error) {
	header := http.Header{}
	header.Set("X-Agent-Key", r.key)
	conn, resp, err := r.dialer.Dial(r.url, header)
	if err != nil {
		if resp != nil {
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			return nil, fmt.Errorf("WebSocket 握手失败: %s", resp.Status)
		}
		return nil, fmt.Errorf("WebSocket 连接失败: %w", err)
	}
	conn.SetReadLimit(agentWSMaxMessage)
	_ = conn.SetReadDeadline(time.Now().Add(agentWSReadWait))
	// The platform pings every 30 seconds; answering extends our read deadline.
	conn.SetPingHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(agentWSReadWait))
		return conn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(agentWSWriteWait))
	})
	conn.EnableWriteCompression(true)
	return conn, nil
}

func (r *wsReporter) readLoop(conn *websocket.Conn) {
	for {
		var msg agentproto.WSMessage
		if err := conn.ReadJSON(&msg); err != nil {
			r.drop(conn, err)
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(agentWSReadWait))

		switch msg.Type {
		case agentproto.WSAck, agentproto.WSError:
			r.deliver(msg)
		case agentproto.WSHelloAck:
			r.log.Debug("agent websocket ready", "hostId", ackHostID(msg.Ack))
		case agentproto.WSConfig:
			// Reserved for server-pushed collection overrides.
			r.log.Info("收到服务端配置", "config", msg.Config)
		}
	}
}

func (r *wsReporter) deliver(msg agentproto.WSMessage) {
	r.mu.Lock()
	ch := r.pending[msg.ID]
	if ch != nil {
		delete(r.pending, msg.ID)
	}
	r.mu.Unlock()
	if ch == nil {
		return
	}

	res := ackResult{}
	switch {
	case msg.Type == agentproto.WSError:
		res.err = errors.New(msg.Error)
	case msg.Ack == nil:
		res.err = errors.New("服务端返回了空的确认")
	default:
		res.ack = *msg.Ack
	}
	select {
	case ch <- res:
	default:
	}
}

func (r *wsReporter) drop(conn *websocket.Conn, cause error) {
	r.mu.Lock()
	if r.conn != conn {
		r.mu.Unlock()
		return
	}
	r.conn = nil
	pending := r.pending
	r.pending = make(map[string]chan ackResult)
	r.mu.Unlock()

	_ = conn.Close()
	failPending(pending, fmt.Errorf("连接已断开: %w", cause))
}

func (r *wsReporter) writeJSON(conn *websocket.Conn, msg agentproto.WSMessage) error {
	_ = conn.SetWriteDeadline(time.Now().Add(agentWSWriteWait))
	return conn.WriteJSON(msg)
}

func failPending(pending map[string]chan ackResult, err error) {
	for _, ch := range pending {
		select {
		case ch <- ackResult{err: err}:
		default:
		}
	}
}

func randomMessageID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func ackHostID(ack *agentproto.Ack) uint {
	if ack == nil {
		return 0
	}
	return ack.HostID
}
