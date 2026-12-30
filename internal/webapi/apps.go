package webapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"SigxorOperations/internal/storage"
)

type appWriteRequest struct {
	Slug                *string   `json:"slug"`
	Name                *string   `json:"name"`
	Description         *string   `json:"description"`
	Server              *string   `json:"server"`
	Tags                *[]string `json:"tags"`
	Enabled             *bool     `json:"enabled"`
	HeartbeatTimeoutSec *int      `json:"heartbeatTimeoutSec"`
	RetentionMaxCount   *int      `json:"retentionMaxCount"`
	RetentionMaxAgeDays *int      `json:"retentionMaxAgeDays"`
	ExpectedBackupHours *int      `json:"expectedBackupHours"`
}

func (s *Server) listApps(w http.ResponseWriter, r *http.Request) {
	page, per := pageParams(r)
	apps, total, err := s.cfg.Apps.ListPage(storage.AppFilter{
		Q:       strings.TrimSpace(r.URL.Query().Get("q")),
		Enabled: boolParam(r, "enabled"),
		Page:    page,
		Per:     per,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取应用列表失败")
		return
	}
	items := make([]map[string]any, 0, len(apps))
	for i := range apps {
		items = append(items, appJSON(&apps[i]))
	}
	writeJSON(w, http.StatusOK, listResponse(items, total, page, per))
}

func (s *Server) createApp(w http.ResponseWriter, r *http.Request) {
	var req appWriteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	if req.Slug == nil || req.Name == nil {
		writeError(w, http.StatusBadRequest, "slug 和 name 必填")
		return
	}
	if req.Server == nil || strings.TrimSpace(*req.Server) == "" {
		writeError(w, http.StatusBadRequest, "server 必填，请选择服务器")
		return
	}
	tags, err := encodeTags(req.Tags)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	app := &storage.App{
		Slug:                *req.Slug,
		Name:                *req.Name,
		Tags:                tags,
		Enabled:             true,
		HeartbeatTimeoutSec: s.settingInt("default_heartbeat_timeout_sec", s.cfg.Defaults.HeartbeatTimeoutSec),
		RetentionMaxCount:   s.settingInt("default_retention_count", s.cfg.Defaults.RetentionCount),
		RetentionMaxAgeDays: s.settingInt("default_retention_days", s.cfg.Defaults.RetentionDays),
	}
	if req.Description != nil {
		app.Description = *req.Description
	}
	if req.Server != nil {
		app.Server = strings.TrimSpace(*req.Server)
	}
	if req.Enabled != nil {
		app.Enabled = *req.Enabled
	}
	if req.HeartbeatTimeoutSec != nil {
		if *req.HeartbeatTimeoutSec < 0 {
			writeError(w, http.StatusBadRequest, "heartbeatTimeoutSec 不能为负")
			return
		}
		app.HeartbeatTimeoutSec = *req.HeartbeatTimeoutSec
	}
	if req.RetentionMaxCount != nil {
		if *req.RetentionMaxCount < 0 {
			writeError(w, http.StatusBadRequest, "retentionMaxCount 不能为负")
			return
		}
		app.RetentionMaxCount = *req.RetentionMaxCount
	}
	if req.RetentionMaxAgeDays != nil {
		if *req.RetentionMaxAgeDays < 0 {
			writeError(w, http.StatusBadRequest, "retentionMaxAgeDays 不能为负")
			return
		}
		app.RetentionMaxAgeDays = *req.RetentionMaxAgeDays
	}
	if req.ExpectedBackupHours != nil {
		if *req.ExpectedBackupHours < 0 {
			writeError(w, http.StatusBadRequest, "expectedBackupHours 不能为负")
			return
		}
		app.ExpectedBackupHours = *req.ExpectedBackupHours
	}
	created, err := s.cfg.Apps.Create(app)
	if err != nil {
		writeError(w, statusFor(err), "创建应用失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, appJSON(created))
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "应用 ID 无效")
		return
	}
	app, err := s.cfg.Apps.GetByID(id)
	if err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	writeJSON(w, http.StatusOK, appJSON(app))
}

func (s *Server) updateApp(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "应用 ID 无效")
		return
	}
	if _, err := s.cfg.Apps.GetByID(id); err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	var req appWriteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	updates := map[string]any{}
	if req.Slug != nil {
		updates["slug"] = *req.Slug
	}
	if req.Name != nil {
		if strings.TrimSpace(*req.Name) == "" {
			writeError(w, http.StatusBadRequest, "name 不能为空")
			return
		}
		updates["name"] = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		updates["description"] = *req.Description
	}
	if req.Server != nil {
		updates["server"] = *req.Server
	}
	if req.Tags != nil {
		tags, err := encodeTags(req.Tags)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		updates["tags"] = tags
	}
	if req.Enabled != nil {
		updates["enabled"] = *req.Enabled
	}
	if req.HeartbeatTimeoutSec != nil {
		if *req.HeartbeatTimeoutSec < 0 {
			writeError(w, http.StatusBadRequest, "heartbeatTimeoutSec 不能为负")
			return
		}
		updates["heartbeat_timeout_sec"] = *req.HeartbeatTimeoutSec
	}
	if req.RetentionMaxCount != nil {
		if *req.RetentionMaxCount < 0 {
			writeError(w, http.StatusBadRequest, "retentionMaxCount 不能为负")
			return
		}
		updates["retention_max_count"] = *req.RetentionMaxCount
	}
	if req.RetentionMaxAgeDays != nil {
		if *req.RetentionMaxAgeDays < 0 {
			writeError(w, http.StatusBadRequest, "retentionMaxAgeDays 不能为负")
			return
		}
		updates["retention_max_age_days"] = *req.RetentionMaxAgeDays
	}
	if req.ExpectedBackupHours != nil {
		if *req.ExpectedBackupHours < 0 {
			writeError(w, http.StatusBadRequest, "expectedBackupHours 不能为负")
			return
		}
		updates["expected_backup_hours"] = *req.ExpectedBackupHours
	}
	updated, err := s.cfg.Apps.Update(id, updates)
	if err != nil {
		writeError(w, statusFor(err), "更新应用失败: "+err.Error())
		return
	}
	// Archiving an app must also silence its probes.
	if req.Enabled != nil && !*req.Enabled {
		if err := s.cfg.Probes.UpdateForApp(id, map[string]any{"enabled": false}); err != nil {
			writeError(w, http.StatusInternalServerError, "应用已停用，但停用探针失败")
			return
		}
	}
	writeJSON(w, http.StatusOK, appJSON(updated))
}

// archiveApp is a soft delete: history and backups are kept.
func (s *Server) archiveApp(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "应用 ID 无效")
		return
	}
	if _, err := s.cfg.Apps.GetByID(id); err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	if _, err := s.cfg.Apps.Update(id, map[string]any{"enabled": false}); err != nil {
		writeError(w, http.StatusInternalServerError, "停用应用失败")
		return
	}
	_ = s.cfg.Probes.UpdateForApp(id, map[string]any{"enabled": false})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "应用 ID 无效")
		return
	}
	if _, err := s.cfg.Apps.GetByID(id); err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	keys, err := s.cfg.Keys.List(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取密钥失败")
		return
	}
	items := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		items = append(items, map[string]any{
			"id":         k.ID,
			"name":       k.Name,
			"prefix":     k.Prefix,
			"lastUsedAt": k.LastUsedAt,
			"revokedAt":  k.RevokedAt,
			"createdAt":  k.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "应用 ID 无效")
		return
	}
	if _, err := s.cfg.Apps.GetByID(id); err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "请求体格式错误")
			return
		}
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = "default"
	}
	plain, key, err := s.cfg.Keys.Create(id, req.Name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建密钥失败")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":       plain,
		"id":        key.ID,
		"name":      key.Name,
		"prefix":    key.Prefix,
		"createdAt": key.CreatedAt,
	})
}

func (s *Server) revokeKey(w http.ResponseWriter, r *http.Request) {
	appID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "应用 ID 无效")
		return
	}
	keyID, err := parseID(r, "keyId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "密钥 ID 无效")
		return
	}
	if err := s.cfg.Keys.Revoke(appID, keyID); err != nil {
		writeError(w, statusFor(err), "吊销密钥失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) listAppHeartbeats(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "应用 ID 无效")
		return
	}
	if _, err := s.cfg.Apps.GetByID(id); err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	rows, err := s.cfg.Heartbeats.List(id)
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

func (s *Server) listAppProbes(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "应用 ID 无效")
		return
	}
	if _, err := s.cfg.Apps.GetByID(id); err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	rows, err := s.cfg.Probes.ListAll(&id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取探针失败")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		items = append(items, probeJSON(&rows[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) listAppBackups(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "应用 ID 无效")
		return
	}
	if _, err := s.cfg.Apps.GetByID(id); err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	s.listBackupsFor(w, r, &id)
}

func encodeTags(tags *[]string) (string, error) {
	if tags == nil {
		return "", nil
	}
	if len(*tags) > 20 {
		return "", errTagsTooMany
	}
	clean := make([]string, 0, len(*tags))
	for _, t := range *tags {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if len([]rune(t)) > 32 {
			return "", errTagTooLong
		}
		clean = append(clean, t)
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

type clientError string

func (e clientError) Error() string { return string(e) }

const (
	errTagsTooMany clientError = "标签最多 20 个"
	errTagTooLong  clientError = "单个标签最多 32 个字符"
)
