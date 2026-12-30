// Package retention deletes expired backups and prunes observation history.
package retention

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"SigxorOperations/internal/blob"
	"SigxorOperations/internal/storage"
)

// Cleaner runs retention and overdue checks.
type Cleaner struct {
	Apps         *storage.AppStore
	Backups      *storage.BackupStore
	Pending      *storage.PendingUploadStore
	Probes       *storage.ProbeStore
	Events       *storage.EventStore
	Settings     *storage.SettingStore
	Hosts        *storage.HostStore
	Blobs        blob.Backend
	DailyEvery   time.Duration
	OverdueEvery time.Duration
	PendingEvery time.Duration
	Log          *slog.Logger
}

// pendingMaxAge is a little longer than the signed upload URL lifetime, so a
// client that is still uploading is never swept.
const pendingMaxAge = blob.UploadTTL + 2*time.Hour

func (c *Cleaner) Run(ctx context.Context) {
	if c.DailyEvery <= 0 {
		c.DailyEvery = 24 * time.Hour
	}
	if c.OverdueEvery <= 0 {
		c.OverdueEvery = time.Hour
	}
	if c.PendingEvery <= 0 {
		c.PendingEvery = 30 * time.Minute
	}
	daily := time.NewTicker(c.DailyEvery)
	defer daily.Stop()
	overdue := time.NewTicker(c.OverdueEvery)
	defer overdue.Stop()
	pending := time.NewTicker(c.PendingEvery)
	defer pending.Stop()

	c.CleanOnce(time.Now().UTC())
	c.CheckOverdue(time.Now().UTC())
	c.SweepPending(time.Now().UTC())
	for {
		select {
		case <-ctx.Done():
			return
		case <-daily.C:
			c.CleanOnce(time.Now().UTC())
		case <-overdue.C:
			c.CheckOverdue(time.Now().UTC())
		case <-pending.C:
			c.SweepPending(time.Now().UTC())
		}
	}
}

// CleanOnce applies per-app retention and prunes old probe results/events.
func (c *Cleaner) CleanOnce(now time.Time) {
	apps, err := c.Apps.ListAll()
	if err != nil {
		c.Log.Error("retention: list apps", "err", err)
		return
	}
	for _, app := range apps {
		candidates, err := c.Backups.RetentionCandidates(app.ID, app.RetentionMaxCount, app.RetentionMaxAgeDays, now)
		if err != nil {
			c.Log.Error("retention: candidates", "app", app.Slug, "err", err)
			continue
		}
		if len(candidates) == 0 {
			continue
		}
		ids := make([]uint, 0, len(candidates))
		currentBackend := c.Blobs.Info().Kind
		for _, b := range candidates {
			if b.StorageBackend != "" && b.StorageBackend != currentBackend {
				c.Log.Warn("retention: skip backup from a different backend",
					"app", app.Slug, "id", b.ID, "backend", b.StorageBackend, "current", currentBackend)
				continue
			}
			ids = append(ids, b.ID)
		}
		if len(ids) == 0 {
			continue
		}
		// Delete rows first, then payloads: an orphaned file is recoverable by
		// hand, while a row pointing at a deleted file is a support ticket.
		rows, err := c.Backups.DeleteByIDs(ids)
		if err != nil {
			c.Log.Error("retention: delete rows", "app", app.Slug, "err", err)
			continue
		}
		removed := 0
		for _, b := range rows {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			err := c.Blobs.Remove(ctx, b.StoragePath)
			cancel()
			if err != nil {
				c.Log.Warn("retention: remove payload", "path", b.StoragePath, "err", err)
				continue
			}
			removed++
		}
		c.Log.Info("retention: pruned backups", "app", app.Slug, "rows", len(rows), "files", removed)
	}

	probeDays := intSetting(c.Settings, "probe_result_retention_days", 7)
	if probeDays > 0 {
		cutoff := now.AddDate(0, 0, -probeDays)
		if n, err := c.Probes.PruneResults(cutoff); err != nil {
			c.Log.Error("retention: prune probe results", "err", err)
		} else if n > 0 {
			c.Log.Info("retention: pruned probe results", "rows", n)
		}
	}
	eventDays := intSetting(c.Settings, "event_retention_days", 90)
	if eventDays > 0 {
		cutoff := now.AddDate(0, 0, -eventDays)
		if n, err := c.Events.Prune(cutoff); err != nil {
			c.Log.Error("retention: prune events", "err", err)
		} else if n > 0 {
			c.Log.Info("retention: pruned events", "rows", n)
		}
	}

	if c.Hosts != nil {
		for _, spec := range []struct {
			key   string
			def   int
			prune func(time.Time) (int64, error)
			name  string
		}{
			{"host_snapshot_retention_days", 7, c.Hosts.PruneSnapshots, "host snapshots"},
			{"host_process_retention_days", 2, c.Hosts.PruneProcesses, "host processes"},
			{"host_service_retention_days", 3, c.Hosts.PruneServices, "host services"},
		} {
			days := intSetting(c.Settings, spec.key, spec.def)
			if days <= 0 {
				continue
			}
			cutoff := now.AddDate(0, 0, -days)
			if n, err := spec.prune(cutoff); err != nil {
				c.Log.Error("retention: prune "+spec.name, "err", err)
			} else if n > 0 {
				c.Log.Info("retention: pruned "+spec.name, "rows", n)
			}
		}
	}
}

// SweepPending removes direct-upload sessions that were never completed and the
// objects they left behind. Rows are deleted first because a session older than
// the URL lifetime can no longer be completed.
func (c *Cleaner) SweepPending(now time.Time) {
	if c.Pending == nil {
		return
	}
	rows, err := c.Pending.DeleteExpired(now.Add(-pendingMaxAge))
	if err != nil {
		c.Log.Error("pending: list expired", "err", err)
		return
	}
	if len(rows) == 0 {
		return
	}
	current := c.Blobs.Info().Kind
	removed := 0
	for _, p := range rows {
		if p.StorageBackend != "" && p.StorageBackend != current {
			c.Log.Warn("pending: skip object from a different backend",
				"key", p.ObjectKey, "backend", p.StorageBackend, "current", current)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := c.Blobs.Remove(ctx, p.ObjectKey)
		cancel()
		if err != nil {
			c.Log.Warn("pending: remove abandoned object", "key", p.ObjectKey, "err", err)
			continue
		}
		removed++
	}
	c.Log.Info("pending: swept abandoned uploads", "sessions", len(rows), "objects", removed)
}

// CheckOverdue emits a warning when an app's expected backup interval is
// missed. Reminders are deduplicated to one per 12 hours per app.
func (c *Cleaner) CheckOverdue(now time.Time) {
	apps, err := c.Apps.ListAll()
	if err != nil {
		c.Log.Error("overdue: list apps", "err", err)
		return
	}
	for _, app := range apps {
		if !app.Enabled || app.ExpectedBackupHours <= 0 {
			continue
		}
		deadline := now.Add(-time.Duration(app.ExpectedBackupHours) * time.Hour)
		latest, err := c.Backups.LatestForApp(app.ID)
		if err == nil && !latest.CreatedAt.Before(deadline) {
			continue
		}
		if err != nil && err != storage.ErrNotFound {
			c.Log.Error("overdue: latest backup", "app", app.Slug, "err", err)
			continue
		}
		exists, err := c.Events.ExistsSince(storage.EventBackupOverdue, &app.ID, now.Add(-12*time.Hour))
		if err != nil {
			c.Log.Error("overdue: dedupe check", "app", app.Slug, "err", err)
			continue
		}
		if exists {
			continue
		}
		msg := "应用没有任何备份"
		if latest != nil {
			msg = "最近一次备份在 " + latest.CreatedAt.UTC().Format(time.RFC3339) + "，已超过预期间隔"
		}
		ev := &storage.Event{
			AppID:     &app.ID,
			Kind:      storage.EventBackupOverdue,
			Severity:  storage.SeverityWarning,
			Title:     "备份逾期: " + app.Name,
			Message:   msg,
			CreatedAt: now,
		}
		if err := c.Events.Create(ev); err != nil {
			c.Log.Error("overdue: create event", "app", app.Slug, "err", err)
		}
	}
}

func intSetting(s *storage.SettingStore, key string, def int) int {
	v := s.GetDefault(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
