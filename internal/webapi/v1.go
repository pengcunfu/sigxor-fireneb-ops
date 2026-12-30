package webapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"SigxorOperations/internal/storage"
)

// v1Status is the connectivity/integration check for an app.
func (s *Server) v1Status(w http.ResponseWriter, r *http.Request) {
	app := currentApp(r)
	count, _ := s.cfg.Backups.CountForApp(app.ID)
	latest, err := s.cfg.Backups.LatestForApp(app.ID)
	var latestJSON any
	if err == nil {
		latestJSON = backupJSON(latest)
	}
	probes, _ := s.cfg.Probes.ListAll(&app.ID)
	pc := map[string]int{storage.StatusUp: 0, storage.StatusDown: 0, storage.StatusUnknown: 0}
	for _, p := range probes {
		pc[p.Status]++
	}
	hbs, _ := s.cfg.Heartbeats.List(app.ID)
	hc := map[string]int{storage.HeartbeatOK: 0, storage.HeartbeatError: 0, storage.HeartbeatStale: 0}
	for _, h := range hbs {
		hc[h.Status]++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"app":        appJSON(app),
		"version":    s.cfg.Version,
		"time":       time.Now().UTC(),
		"backups":    map[string]any{"count": count, "latest": latestJSON},
		"probes":     pc,
		"heartbeats": hc,
	})
}

func (s *Server) v1App(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, appJSON(currentApp(r)))
}

func (s *Server) v1Upload(w http.ResponseWriter, r *http.Request) {
	s.ingestBackup(w, r, currentApp(r))
}

func (s *Server) v1Presign(w http.ResponseWriter, r *http.Request) {
	s.presignBackup(w, r, currentApp(r))
}

func (s *Server) v1Complete(w http.ResponseWriter, r *http.Request) {
	app := currentApp(r)
	s.completeBackup(w, r, &app.ID)
}

func (s *Server) v1ListBackups(w http.ResponseWriter, r *http.Request) {
	app := currentApp(r)
	s.listBackupsFor(w, r, &app.ID)
}

func (s *Server) v1GetBackup(w http.ResponseWriter, r *http.Request) {
	app := currentApp(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "备份 ID 无效")
		return
	}
	b, err := s.cfg.Backups.GetForApp(app.ID, id)
	if err != nil {
		writeError(w, statusFor(err), "备份不存在")
		return
	}
	writeJSON(w, http.StatusOK, backupJSON(b))
}

func (s *Server) v1DeleteBackup(w http.ResponseWriter, r *http.Request) {
	app := currentApp(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "备份 ID 无效")
		return
	}
	existing, err := s.cfg.Backups.GetForApp(app.ID, id)
	if err != nil {
		writeError(w, statusFor(err), "备份不存在")
		return
	}
	if !s.backupBackendMatches(existing) {
		writeError(w, http.StatusConflict, "该备份保存在 "+existing.StorageBackend+" 存储，当前存储配置已切换")
		return
	}
	b, err := s.cfg.Backups.Delete(id)
	if err != nil {
		writeError(w, statusFor(err), "删除备份失败")
		return
	}
	if err := s.removePayload(b.StoragePath); err != nil {
		slog.Warn("v1: backup row deleted but payload remains", "id", b.ID, "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) v1DownloadBackup(w http.ResponseWriter, r *http.Request) {
	app := currentApp(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "备份 ID 无效")
		return
	}
	b, err := s.cfg.Backups.GetForApp(app.ID, id)
	if err != nil {
		writeError(w, statusFor(err), "备份不存在")
		return
	}
	s.serveBackupFile(w, r, b)
}

type heartbeatRequest struct {
	Instance          string          `json:"instance"`
	Name              string          `json:"name"`
	Hostname          string          `json:"hostname"`
	Version           string          `json:"version"`
	Status            string          `json:"status"`
	Message           string          `json:"message"`
	Metadata          json.RawMessage `json:"metadata"`
	StaleAfterSeconds *int            `json:"staleAfterSeconds"`
}

func (s *Server) v1Heartbeat(w http.ResponseWriter, r *http.Request) {
	app := currentApp(r)
	var req heartbeatRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	meta, err := normalizeMetadata(string(req.Metadata))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = storage.HeartbeatOK
	}
	if status != storage.HeartbeatOK && status != storage.HeartbeatError {
		writeError(w, http.StatusBadRequest, "status 只能是 ok 或 error")
		return
	}
	staleAfter := 0
	if req.StaleAfterSeconds != nil {
		if *req.StaleAfterSeconds != 0 && *req.StaleAfterSeconds < 30 {
			writeError(w, http.StatusBadRequest, "staleAfterSeconds 必须为 0（跟随应用设置）或不小于 30")
			return
		}
		staleAfter = *req.StaleAfterSeconds
	}
	hb, transition, err := s.cfg.Heartbeats.Report(app.ID, storage.HeartbeatReport{
		Instance:      strings.TrimSpace(req.Instance),
		Name:          truncateRunes(req.Name, 128),
		Hostname:      truncateRunes(req.Hostname, 255),
		Version:       truncateRunes(req.Version, 64),
		Status:        status,
		Message:       truncateRunes(req.Message, 1024),
		Metadata:      meta,
		StaleAfterSec: staleAfter,
	}, time.Now().UTC())
	if err != nil {
		writeError(w, statusFor(err), "保存心跳失败")
		return
	}
	effective := app.HeartbeatTimeoutSec
	if hb.StaleAfterSec > 0 {
		effective = hb.StaleAfterSec
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"instance":          hb.Instance,
		"status":            hb.Status,
		"lastSeen":          hb.LastSeen,
		"staleAfterSeconds": effective,
		"transition":        transition,
	})
}

func (s *Server) v1ListHeartbeats(w http.ResponseWriter, r *http.Request) {
	app := currentApp(r)
	rows, err := s.cfg.Heartbeats.List(app.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取心跳失败")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		items = append(items, heartbeatJSON(&rows[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
