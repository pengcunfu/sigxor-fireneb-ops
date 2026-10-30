package blob

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// ErrNotConfigured means the storage backend could not be built (for example,
// COS credentials are missing). The admin UI stays reachable so the operator
// can fix the configuration.
var ErrNotConfigured = errors.New("storage backend is not configured")

// Manager holds the active backend and allows the admin settings page to swap
// it at runtime without restarting the process.
type Manager struct {
	mu      sync.RWMutex
	cfg     Config
	backend Backend
	err     error
}

// NewManager builds the initial backend. A broken configuration is recorded
// instead of aborting startup.
func NewManager(cfg Config) *Manager {
	m := &Manager{cfg: cfg}
	if b, err := New(cfg); err != nil {
		m.err = err
	} else {
		m.backend = b
	}
	return m
}

// Reload validates and swaps in a new backend. The old backend stays active if
// the new configuration is invalid.
func (m *Manager) Reload(cfg Config) error {
	b, err := New(cfg)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.cfg = cfg
	m.backend = b
	m.err = nil
	m.mu.Unlock()
	return nil
}

func (m *Manager) active() (Backend, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.backend == nil {
		if m.err != nil {
			return nil, m.err
		}
		return nil, ErrNotConfigured
	}
	return m.backend, nil
}

// Error returns the current configuration error, or "" when healthy.
func (m *Manager) Error() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.err == nil {
		return ""
	}
	return m.err.Error()
}

// Config returns the active configuration (contains secrets; never expose).
func (m *Manager) Config() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}

// Direct returns the active backend as a DirectBackend. Backends that cannot
// sign upload URLs (local) report ErrNotSupported.
func (m *Manager) Direct() (DirectBackend, error) {
	b, err := m.active()
	if err != nil {
		return nil, err
	}
	d, ok := b.(DirectBackend)
	if !ok {
		return nil, ErrNotSupported
	}
	return d, nil
}

func (m *Manager) Info() BackendInfo {
	if b, err := m.active(); err == nil {
		return b.Info()
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return BackendInfo{Kind: m.cfg.Backend}
}

func (m *Manager) Save(ctx context.Context, r io.Reader, appID uint, maxBytes int64) (Info, error) {
	b, err := m.active()
	if err != nil {
		return Info{}, err
	}
	return b.Save(ctx, r, appID, maxBytes)
}

func (m *Manager) Open(ctx context.Context, key string) (io.ReadSeekCloser, time.Time, error) {
	b, err := m.active()
	if err != nil {
		return nil, time.Time{}, err
	}
	return b.Open(ctx, key)
}

func (m *Manager) PresignGet(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
	b, err := m.active()
	if err != nil {
		return "", err
	}
	return b.PresignGet(ctx, key, filename, ttl)
}

func (m *Manager) Remove(ctx context.Context, key string) error {
	b, err := m.active()
	if err != nil {
		return err
	}
	return b.Remove(ctx, key)
}

func (m *Manager) SweepTemp(maxAge time.Duration) (int, error) {
	b, err := m.active()
	if err != nil {
		return 0, nil // misconfigured: nothing to sweep
	}
	return b.SweepTemp(maxAge)
}
