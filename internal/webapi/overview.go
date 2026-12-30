package webapi

import (
	"net/http"
	"time"

	"SigxorOperations/internal/storage"
)

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()

	apps, err := s.cfg.Apps.ListAll()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取应用失败")
		return
	}
	enabled := 0
	for _, a := range apps {
		if a.Enabled {
			enabled++
		}
	}

	backupCount, _ := s.cfg.Backups.Count()
	backupSize, _ := s.cfg.Backups.TotalSize()
	recentCount, recentSize, _ := s.cfg.Backups.StatsSince(now.Add(-24 * time.Hour))
	probeCounts, _ := s.cfg.Probes.CountByStatus()
	heartbeatCounts, _ := s.cfg.Heartbeats.CountByStatus()
	hostCounts, _ := s.cfg.Hosts.CountByStatus()
	unacked, _ := s.cfg.Events.CountUnacked()
	recentEvents, _ := s.cfg.Events.Recent(10)

	summaries := make([]map[string]any, 0, len(apps))
	for _, a := range apps {
		latest, err := s.cfg.Backups.LatestForApp(a.ID)
		var latestJSON any
		if err == nil {
			latestJSON = backupJSON(latest)
		}
		probes, _ := s.cfg.Probes.ListAll(&a.ID)
		pc := map[string]int{storage.StatusUp: 0, storage.StatusDown: 0, storage.StatusUnknown: 0}
		for _, p := range probes {
			pc[p.Status]++
		}
		hbs, _ := s.cfg.Heartbeats.List(a.ID)
		hc := map[string]int{storage.HeartbeatOK: 0, storage.HeartbeatError: 0, storage.HeartbeatStale: 0}
		for _, h := range hbs {
			hc[h.Status]++
		}
		overdue := false
		if a.ExpectedBackupHours > 0 {
			deadline := now.Add(-time.Duration(a.ExpectedBackupHours) * time.Hour)
			overdue = latest == nil || latest.CreatedAt.Before(deadline)
		}
		summaries = append(summaries, map[string]any{
			"app":           appJSON(&a),
			"latestBackup":  latestJSON,
			"probes":        pc,
			"heartbeats":    hc,
			"backupOverdue": overdue,
		})
	}

	eventItems := make([]map[string]any, 0, len(recentEvents))
	for i := range recentEvents {
		eventItems = append(eventItems, eventJSON(&recentEvents[i]))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"apps": map[string]any{"total": len(apps), "enabled": enabled},
		"backups": map[string]any{
			"total":       backupCount,
			"size":        backupSize,
			"last24h":     recentCount,
			"sizeLast24h": recentSize,
		},
		"probes":       probeCounts,
		"heartbeats":   heartbeatCounts,
		"hosts":        hostCounts,
		"events":       map[string]any{"unacked": unacked},
		"recentEvents": eventItems,
		"appSummaries": summaries,
		"serverTime":   now,
		"storage":      s.cfg.Blobs.Info().Kind,
	})
}
