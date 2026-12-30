// Package agent holds the server-side background workers around agent
// reporting. The collector that runs inside cmd/agent lives in
// internal/agent/collector; this package only contains the offline sweeper.
package agent

import (
	"context"
	"log/slog"
	"time"

	"SigxorOperations/internal/storage"
)

// Sweeper marks hosts offline when their agent stops reporting. Each host's
// own OfflineAfterSec threshold applies.
type Sweeper struct {
	Hosts *storage.HostStore
	Tick  time.Duration
	Log   *slog.Logger
}

func (s *Sweeper) Run(ctx context.Context) {
	if s.Tick <= 0 {
		s.Tick = 30 * time.Second
	}
	ticker := time.NewTicker(s.Tick)
	defer ticker.Stop()
	s.Scan()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Scan()
		}
	}
}

// Scan runs one offline-detection pass; exported for tests and manual runs.
func (s *Sweeper) Scan() {
	now := time.Now().UTC()
	stale, err := s.Hosts.ListOffline(now)
	if err != nil {
		s.Log.Error("agent: list offline hosts", "err", err)
		return
	}
	for _, h := range stale {
		changed, err := s.Hosts.MarkOffline(h.ID, now)
		if err != nil {
			s.Log.Error("agent: mark host offline", "host", h.ID, "err", err)
			continue
		}
		if changed {
			s.Log.Warn("agent host offline", "host", h.Hostname, "id", h.ID)
		}
	}
}
