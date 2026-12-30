package probe

import (
	"context"
	"log/slog"
	"time"

	"SigxorOperations/internal/storage"
)

// Sweeper marks heartbeats stale when an app stops reporting.
type Sweeper struct {
	Apps       *storage.AppStore
	Heartbeats *storage.HeartbeatStore
	Tick       time.Duration
	Log        *slog.Logger
}

func (s *Sweeper) Run(ctx context.Context) {
	if s.Tick <= 0 {
		s.Tick = 30 * time.Second
	}
	ticker := time.NewTicker(s.Tick)
	defer ticker.Stop()
	s.scan()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.scan()
		}
	}
}

func (s *Sweeper) scan() {
	now := time.Now().UTC()
	apps, err := s.Apps.ListAll()
	if err != nil {
		s.Log.Error("heartbeat: list apps", "err", err)
		return
	}
	for _, app := range apps {
		if !app.Enabled || app.HeartbeatTimeoutSec <= 0 {
			continue
		}
		timeout := time.Duration(app.HeartbeatTimeoutSec) * time.Second
		stale, err := s.Heartbeats.ListStale(app.ID, now, timeout)
		if err != nil {
			s.Log.Error("heartbeat: list stale", "app", app.ID, "err", err)
			continue
		}
		for _, hb := range stale {
			changed, err := s.Heartbeats.MarkStale(hb.ID, app.ID, hb.Instance, now)
			if err != nil {
				s.Log.Error("heartbeat: mark stale", "app", app.ID, "instance", hb.Instance, "err", err)
				continue
			}
			if changed {
				s.Log.Warn("heartbeat stale", "app", app.Slug, "instance", hb.Instance)
			}
		}
	}
}
