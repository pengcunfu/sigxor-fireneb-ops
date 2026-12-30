package webapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"SigxorOperations/internal/agentproto"
	"SigxorOperations/internal/storage"
)

const (
	agentWSWriteTimeout = 10 * time.Second
	agentWSPongWait     = 90 * time.Second
	agentWSPingPeriod   = 30 * time.Second
	agentWSMaxMessage   = 4 << 20
)

var agentWSUpgrader = websocket.Upgrader{
	ReadBufferSize:    16 * 1024,
	WriteBufferSize:   16 * 1024,
	EnableCompression: true,
	// The agent is a Go client and authenticates with X-Agent-Key, so browser
	// origin checks do not apply.
	CheckOrigin: func(*http.Request) bool { return true },
}

// agentWSClient is one live agent connection. The platform keeps one per host;
// a reconnect replaces the previous socket.
type agentWSClient struct {
	hostID   uint
	remoteIP string
	conn     *websocket.Conn

	writeMu sync.Mutex
}

func (c *agentWSClient) write(msg agentproto.WSMessage) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(agentWSWriteTimeout))
	return c.conn.WriteJSON(msg)
}

func (c *agentWSClient) pingLoop(done <-chan struct{}) {
	ticker := time.NewTicker(agentWSPingPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			c.writeMu.Lock()
			_ = c.conn.SetWriteDeadline(time.Now().Add(agentWSWriteTimeout))
			err := c.conn.WriteMessage(websocket.PingMessage, nil)
			c.writeMu.Unlock()
			if err != nil {
				_ = c.conn.Close()
				return
			}
		}
	}
}

// agentWS is the single long-lived channel for agent traffic. The handshake is
// authenticated by requireAgentKey, so the host is already known here.
func (s *Server) agentWS(w http.ResponseWriter, r *http.Request) {
	host := currentHost(r)
	if host == nil {
		writeError(w, http.StatusUnauthorized, "Agent Key 无效")
		return
	}

	conn, err := agentWSUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	client := &agentWSClient{hostID: host.ID, remoteIP: clientIP(r), conn: conn}
	s.registerAgentConn(host.ID, client)
	defer func() {
		s.unregisterAgentConn(host.ID, client)
		_ = conn.Close()
	}()

	conn.SetReadLimit(agentWSMaxMessage)
	_ = conn.SetReadDeadline(time.Now().Add(agentWSPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(agentWSPongWait))
	})

	slog.Info("agent websocket connected", "host", host.Name, "id", host.ID, "remote", r.RemoteAddr)

	// Tell the agent the socket is ready. Reports carry the real host identity.
	_ = client.write(agentproto.WSMessage{
		Type: agentproto.WSHelloAck,
		Ack:  &agentproto.Ack{OK: true, HostID: host.ID, Status: host.Status},
	})

	done := make(chan struct{})
	defer close(done)
	go client.pingLoop(done)

	for {
		var msg agentproto.WSMessage
		if err := conn.ReadJSON(&msg); err != nil {
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				slog.Debug("agent websocket closed", "host", host.Name, "id", host.ID, "err", err)
			}
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(agentWSPongWait))

		switch msg.Type {
		case agentproto.WSHello:
			_ = client.write(agentproto.WSMessage{
				Type: agentproto.WSHelloAck,
				ID:   msg.ID,
				Ack:  &agentproto.Ack{OK: true, HostID: host.ID, Status: host.Status},
			})

		case agentproto.WSReport:
			if msg.Report == nil {
				_ = client.write(agentproto.WSMessage{
					Type: agentproto.WSError, ID: msg.ID, Error: "report 不能为空",
				})
				continue
			}
			h, transition, err := s.ingestAgentReport(host, msg.Report, client.remoteIP)
			if err != nil {
				_ = client.write(agentproto.WSMessage{
					Type: agentproto.WSError, ID: msg.ID, Error: err.Error(),
				})
				continue
			}
			_ = client.write(agentproto.WSMessage{
				Type: agentproto.WSAck,
				ID:   msg.ID,
				Ack: &agentproto.Ack{
					OK: true, HostID: h.ID, Status: h.Status, Transition: transition,
				},
			})

		default:
			_ = client.write(agentproto.WSMessage{
				Type: agentproto.WSError, ID: msg.ID, Error: "未知消息类型: " + msg.Type,
			})
		}
	}
}

func (s *Server) registerAgentConn(hostID uint, client *agentWSClient) {
	s.agentConnsMu.Lock()
	old := s.agentConns[hostID]
	s.agentConns[hostID] = client
	s.agentConnsMu.Unlock()
	if old != nil {
		// The agent reconnected before the old socket was torn down. Closing
		// the stale connection also stops its handler goroutine.
		_ = old.conn.Close()
	}
}

func (s *Server) unregisterAgentConn(hostID uint, client *agentWSClient) {
	s.agentConnsMu.Lock()
	if s.agentConns[hostID] == client {
		delete(s.agentConns, hostID)
	}
	s.agentConnsMu.Unlock()
}

// ingestAgentReport is the shared write path for one report. It is used by the
// WebSocket handler; clientIP is the handshake peer address.
func (s *Server) ingestAgentReport(host *storage.Host, rep *agentproto.Report, clientIP string) (*storage.Host, string, error) {
	if strings.TrimSpace(rep.MachineID) == "" {
		return nil, "", errors.New("machineId 不能为空")
	}
	if rep.PublicIP == "" {
		rep.PublicIP = clientIP
		// In desktop mode every agent arrives through the local SSH tunnel,
		// so the TCP peer is 127.0.0.1. Report the address the operator used
		// to register the server instead of a meaningless loopback IP.
		if s.cfg.Desktop && host.SSHHost != "" && isLoopbackIP(rep.PublicIP) {
			rep.PublicIP = host.SSHHost
		}
	}
	h, transition, err := s.cfg.Hosts.Report(host.ID, rep, time.Now().UTC())
	if err != nil {
		return nil, "", err
	}
	s.hookMetricEngine(h.ID, &rep.Snapshot)
	return h, transition, nil
}
