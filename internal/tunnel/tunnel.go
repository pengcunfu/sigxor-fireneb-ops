// Package tunnel keeps a reverse SSH tunnel from the desktop app to every
// registered server. The remote end listens on 127.0.0.1:<assigned port>; the
// agent installed on that server reports to this loopback URL, and the desktop
// forwards the connection back to its local HTTP server.
//
// This is what lets a desktop app behind NAT receive agent reports without
// exposing a public port or deploying the platform on a server.
package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"SigxorOperations/internal/secret"
	"SigxorOperations/internal/sshutil"
	"SigxorOperations/internal/storage"
)

// State values surfaced to the admin UI.
const (
	StateIdle       = "idle"       // no SSH information recorded
	StateConnecting = "connecting" // dialing, forwarding or retrying
	StateReady      = "ready"      // remote loopback port is accepting
	StateError      = "error"      // last attempt failed; see Status message
)

const (
	defaultSyncInterval = 5 * time.Second
	minRetryDelay       = 5 * time.Second
	maxRetryDelay       = time.Minute
	dialTimeout         = 15 * time.Second

	// RemotePort is the loopback port opened on every managed server. It must
	// stay stable across desktop restarts: the agent's agent.yaml points at
	// this exact URL, and changing it would silently stop reporting until the
	// agent is reinstalled. Each server has its own loopback, so one port for
	// all hosts is fine.
	RemotePort = 18095
)

// Manager owns one tunnel per eligible host.
type Manager struct {
	Hosts  *storage.HostStore
	Cipher *secret.Cipher
	Log    *slog.Logger

	// RemotePort is the loopback port bound on each managed server. Zero
	// means the package default (18095). Tests override it.
	RemotePort int

	mu          sync.Mutex
	entries     map[uint]*entry
	target      string
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	syncTick    time.Duration
	started     bool
	syncMu      sync.Mutex // serialises reconcile passes
	initialSync chan struct{}
}

type entry struct {
	fingerprint string

	mu        sync.Mutex
	state     string
	errMsg    string
	port      int
	readyHits int

	cancel context.CancelFunc
}

// New builds a manager. Start must be called before it does anything.
func New(hosts *storage.HostStore, cipher *secret.Cipher, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		Hosts:       hosts,
		Cipher:      cipher,
		Log:         logger,
		RemotePort:  RemotePort,
		entries:     make(map[uint]*entry),
		syncTick:    defaultSyncInterval,
		initialSync: make(chan struct{}),
	}
}

// Start connects localURL (for example http://127.0.0.1:53421) to the tunnels.
// It returns once the first reconcile pass has run.
func (m *Manager) Start(parent context.Context, localURL string) error {
	u, err := url.Parse(localURL)
	if err != nil || u.Host == "" {
		return fmt.Errorf("tunnel: invalid local URL %q: %w", localURL, err)
	}

	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return errors.New("tunnel: already started")
	}
	m.started = true
	m.target = u.Host
	ctx, cancel := context.WithCancel(parent)
	m.cancel = cancel
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.supervise(ctx)
	}()

	// Let the first reconcile pass create the per-host entries before the
	// caller accepts an "install agent" request.
	select {
	case <-m.initialSync:
	case <-time.After(2 * time.Second):
	}
	return nil
}

// Close stops every tunnel and waits for their goroutines.
func (m *Manager) Close() {
	m.mu.Lock()
	cancel := m.cancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.wg.Wait()
}

// ServerURL returns the loopback URL the remote agent should report to, or
// "" when the tunnel is not ready.
func (m *Manager) ServerURL(hostID uint) string {
	e := m.get(hostID)
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state != StateReady || e.port == 0 {
		return ""
	}
	return "http://127.0.0.1:" + strconv.Itoa(e.port)
}

// Status reports the tunnel state and the last error, if any.
func (m *Manager) Status(hostID uint) (state, errMsg string) {
	e := m.get(hostID)
	if e == nil {
		return StateIdle, ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state, e.errMsg
}

func (m *Manager) get(hostID uint) *entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.entries[hostID]
}

func (m *Manager) supervise(ctx context.Context) {
	m.sync(ctx)
	select {
	case <-m.initialSync:
	default:
		close(m.initialSync)
	}

	ticker := time.NewTicker(m.syncTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.sync(ctx)
		}
	}
}

// sync reconciles the tunnel set with the registered hosts. Each pass is cheap
// when nothing changed: entries keyed by a credential/host fingerprint are
// reused, and changed entries are restarted.
func (m *Manager) sync(ctx context.Context) {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()

	hosts, err := m.Hosts.ListAll()
	if err != nil {
		m.Log.Warn("tunnel: list hosts", "err", err)
		return
	}

	seen := make(map[uint]bool, len(hosts))
	for i := range hosts {
		h := &hosts[i]
		eligible := h.SSHHost != "" && h.Enabled
		seen[h.ID] = eligible
		if !eligible {
			m.stopEntry(h.ID)
			continue
		}

		fp := fingerprint(h)
		m.mu.Lock()
		current := m.entries[h.ID]
		if current != nil && current.fingerprint == fp {
			m.mu.Unlock()
			continue
		}
		m.mu.Unlock()

		m.stopEntry(h.ID)

		entryCtx, cancel := context.WithCancel(ctx)
		e := &entry{fingerprint: fp, state: StateConnecting, cancel: cancel}
		m.mu.Lock()
		m.entries[h.ID] = e
		m.mu.Unlock()

		host := *h
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			defer cancel()
			e.run(entryCtx, m, &host)
		}()
	}

	// Drop tunnels for hosts that were deleted.
	m.mu.Lock()
	for id := range m.entries {
		if !seen[id] {
			if e := m.entries[id]; e != nil {
				e.cancel()
			}
			delete(m.entries, id)
		}
	}
	m.mu.Unlock()
}

func (m *Manager) stopEntry(hostID uint) {
	m.mu.Lock()
	e := m.entries[hostID]
	delete(m.entries, hostID)
	m.mu.Unlock()
	if e != nil {
		e.cancel()
	}
}

func (e *entry) run(ctx context.Context, m *Manager, h *storage.Host) {
	delay := minRetryDelay
	for {
		if ctx.Err() != nil {
			return
		}
		e.setState(StateConnecting, "")
		before := e.readyCount()
		err := m.connectAndServe(ctx, h, e)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.New("隧道已关闭")
		}
		e.setState(StateError, err.Error())
		m.Log.Warn("tunnel: connection lost", "host", h.Name, "id", h.ID, "err", err)

		if e.readyCount() > before {
			delay = minRetryDelay
		} else if delay < maxRetryDelay {
			delay *= 2
			if delay > maxRetryDelay {
				delay = maxRetryDelay
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (m *Manager) connectAndServe(ctx context.Context, h *storage.Host, e *entry) error {
	password, err := m.Cipher.Open(h.SSHPassword)
	if err != nil {
		return fmt.Errorf("解密 SSH 密码失败（jwt_secret 可能已更换）: %w", err)
	}
	privateKey, err := m.Cipher.Open(h.SSHPrivateKey)
	if err != nil {
		return fmt.Errorf("解密 SSH 私钥失败（jwt_secret 可能已更换）: %w", err)
	}

	client, err := sshutil.Dial(h.SSHHost, h.SSHPort, h.SSHUser, password, privateKey, dialTimeout)
	if err != nil {
		return fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	// Bind a stable loopback port instead of :0: the agent config written at
	// install time must keep working after the desktop restarts.
	port := m.RemotePort
	if port <= 0 {
		port = RemotePort
	}
	listener, err := client.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("远程端口转发失败（请确认服务器允许 TCP 转发，且 127.0.0.1:%d 未被占用）: %w", port, err)
	}
	defer listener.Close()

	remotePort := listenerPort(listener)
	if remotePort == 0 {
		return errors.New("SSH 服务器没有返回转发端口")
	}
	e.setReady(remotePort)
	m.Log.Info("tunnel: ready", "host", h.Name, "id", h.ID,
		"remote", "127.0.0.1:"+strconv.Itoa(remotePort), "target", m.target)

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = listener.Close()
			_ = client.Close()
		case <-done:
		}
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			return fmt.Errorf("隧道监听结束: %w", err)
		}
		go m.forward(conn, h.ID)
	}
}

// forward pipes one remote agent connection to the desktop's local server.
func (m *Manager) forward(remote net.Conn, hostID uint) {
	defer remote.Close()
	local, err := net.DialTimeout("tcp", m.target, 5*time.Second)
	if err != nil {
		m.Log.Warn("tunnel: dial local server", "host", hostID, "err", err)
		return
	}
	defer local.Close()

	var once sync.Once
	closeBoth := func() {
		_ = remote.Close()
		_ = local.Close()
	}
	go func() {
		_, _ = io.Copy(local, remote)
		once.Do(closeBoth)
	}()
	_, _ = io.Copy(remote, local)
	once.Do(closeBoth)
}

func listenerPort(l net.Listener) int {
	switch addr := l.Addr().(type) {
	case *net.TCPAddr:
		return addr.Port
	}
	// SSH forward listeners report 127.0.0.1:<port>; fall back to parsing.
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(port)
	return n
}

func (e *entry) setState(state, errMsg string) {
	e.mu.Lock()
	e.state = state
	e.errMsg = errMsg
	if state != StateReady {
		e.port = 0
	}
	e.mu.Unlock()
}

func (e *entry) setReady(port int) {
	e.mu.Lock()
	e.state = StateReady
	e.errMsg = ""
	e.port = port
	e.readyHits++
	e.mu.Unlock()
}

func (e *entry) readyCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.readyHits
}

func fingerprint(h *storage.Host) string {
	// Deliberately excludes UpdatedAt: GORM bumps it on every agent report,
	// which would otherwise tear down a healthy tunnel every 30 seconds.
	parts := []string{
		h.SSHHost,
		strconv.Itoa(h.SSHPort),
		h.SSHUser,
		h.SSHPassword,
		h.SSHPrivateKey,
		strconv.FormatBool(h.Enabled),
	}
	return strings.Join(parts, "\x00")
}
