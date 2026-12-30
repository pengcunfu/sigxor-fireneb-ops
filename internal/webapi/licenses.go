package webapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"SigxorOperations/internal/storage"
)

// --- public client endpoints (rate limited in server.go) ---

type licenseVerifyRequest struct {
	MachineCode string `json:"machine_code"`
	LicenseKey  string `json:"license_key"`
	AppKey      string `json:"app_key"`
}

// verifyLicense checks one machine code. HTTP semantics follow the legacy
// fireneb-auth API: 404 unknown, 403 disabled/expired, 200 valid.
func (s *Server) verifyLicense(w http.ResponseWriter, r *http.Request) {
	var req licenseVerifyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	code := strings.TrimSpace(req.MachineCode)
	if code == "" {
		writeError(w, http.StatusBadRequest, "缺少机器码")
		return
	}
	l, err := s.cfg.Licenses.GetByMachine(code)
	if err != nil {
		if err == storage.ErrNotFound {
			writeError(w, http.StatusNotFound, "未找到授权信息")
			return
		}
		writeError(w, http.StatusInternalServerError, "验证授权失败")
		return
	}
	// Optional app binding: when set, the caller must present that app's API key.
	if l.AppID != nil {
		if req.AppKey == "" {
			writeError(w, http.StatusForbidden, "此授权绑定了应用，需要提供 app_key")
			return
		}
		app, _, err := s.cfg.Keys.Authenticate(req.AppKey)
		if err != nil || app.ID != *l.AppID {
			writeError(w, http.StatusForbidden, "app_key 与授权绑定不一致")
			return
		}
	}
	if !l.IsActive {
		writeError(w, http.StatusForbidden, "授权已被禁用")
		return
	}
	now := time.Now().UTC()
	if l.ValidUntil.Before(now) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"status":      "error",
			"message":     "授权已过期",
			"valid_until": l.ValidUntil.Format("2006-01-02"),
		})
		return
	}
	s.cfg.Licenses.TouchVerified(l.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "success",
		"message":        "授权有效",
		"valid_until":    l.ValidUntil.Format("2006-01-02"),
		"days_remaining": daysRemaining(l.ValidUntil, now),
	})
}

// activateLicense pairs a machine code with its license key (legacy flow).
func (s *Server) activateLicense(w http.ResponseWriter, r *http.Request) {
	var req licenseVerifyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	code := strings.TrimSpace(req.MachineCode)
	key := strings.TrimSpace(req.LicenseKey)
	if code == "" || key == "" {
		writeError(w, http.StatusBadRequest, "缺少必要参数")
		return
	}
	l, err := s.cfg.Licenses.GetByMachine(code)
	if err != nil {
		if err == storage.ErrNotFound {
			writeError(w, http.StatusNotFound, "无效的授权码")
			return
		}
		writeError(w, http.StatusInternalServerError, "激活授权失败")
		return
	}
	if l.LicenseKey != key {
		writeError(w, http.StatusForbidden, "授权码与机器码不匹配")
		return
	}
	if !l.IsActive {
		writeError(w, http.StatusForbidden, "此授权码已被禁用")
		return
	}
	now := time.Now().UTC()
	if l.ValidUntil.Before(now) {
		writeError(w, http.StatusForbidden, "此授权码已过期")
		return
	}
	s.cfg.Licenses.TouchVerified(l.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "success",
		"message":        "授权激活成功",
		"valid_until":    l.ValidUntil.Format("2006-01-02"),
		"days_remaining": daysRemaining(l.ValidUntil, now),
	})
}

func daysRemaining(until, now time.Time) int {
	return int(until.Sub(now).Hours() / 24)
}

// --- admin endpoints ---

func licenseJSON(l *storage.License) map[string]any {
	var appID any
	if l.AppID != nil {
		appID = *l.AppID
	}
	return map[string]any{
		"id":             l.ID,
		"machineCode":    l.MachineCode,
		"licenseKey":     l.LicenseKey,
		"name":           l.Name,
		"validUntil":     l.ValidUntil,
		"isActive":       l.IsActive,
		"appId":          appID,
		"lastVerifiedAt": l.LastVerifiedAt,
		"createdAt":      l.CreatedAt,
	}
}

func (s *Server) listLicenses(w http.ResponseWriter, r *http.Request) {
	page, per := pageParams(r)
	items, total, err := s.cfg.Licenses.ListPage(storage.LicenseFilter{
		Query:  r.URL.Query().Get("q"),
		Status: r.URL.Query().Get("status"),
		Page:   page,
		Per:    per,
	})
	if err != nil {
		writeError(w, statusFor(err), "读取授权列表失败")
		return
	}
	out := make([]map[string]any, 0, len(items))
	for i := range items {
		out = append(out, licenseJSON(&items[i]))
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, page, per))
}

type createLicenseRequest struct {
	MachineCode string `json:"machine_code"`
	Name        string `json:"name"`
	Days        int    `json:"days"`
	AppID       *uint  `json:"appId"`
}

func (s *Server) createLicense(w http.ResponseWriter, r *http.Request) {
	admin := currentAdmin(r)
	var req createLicenseRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	code := strings.TrimSpace(req.MachineCode)
	if n := utf8.RuneCountInString(code); n < 6 || n > 128 {
		writeError(w, http.StatusBadRequest, "机器码格式不正确（6-128 字符）")
		return
	}
	if req.Days < 1 || req.Days > 3650 {
		writeError(w, http.StatusBadRequest, "授权天数需在 1-3650 之间")
		return
	}
	if req.AppID != nil {
		if _, err := s.cfg.Apps.GetByID(*req.AppID); err != nil {
			writeError(w, http.StatusBadRequest, "绑定的应用不存在")
			return
		}
	}
	l, err := s.cfg.Licenses.Create(code, strings.TrimSpace(req.Name),
		time.Now().UTC().AddDate(0, 0, req.Days), req.AppID)
	if err != nil {
		writeError(w, statusFor(err), "添加授权失败")
		return
	}
	_ = s.cfg.Licenses.AddAudit(admin.Username, "add", code,
		"添加授权 "+strconv.Itoa(req.Days)+" 天")
	writeJSON(w, http.StatusOK, licenseJSON(l))
}

func (s *Server) revokeLicense(w http.ResponseWriter, r *http.Request) {
	s.licenseActive(w, r, false, "revoke", "授权已禁用")
}

func (s *Server) restoreLicense(w http.ResponseWriter, r *http.Request) {
	s.licenseActive(w, r, true, "restore", "授权已恢复")
}

func (s *Server) licenseActive(w http.ResponseWriter, r *http.Request, active bool, action, msg string) {
	admin := currentAdmin(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "授权 ID 无效")
		return
	}
	if err := s.cfg.Licenses.SetActive(id, active); err != nil {
		writeError(w, statusFor(err), "操作失败")
		return
	}
	if l, err := s.cfg.Licenses.Get(id); err == nil {
		_ = s.cfg.Licenses.AddAudit(admin.Username, action, l.MachineCode, msg)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) deleteLicense(w http.ResponseWriter, r *http.Request) {
	admin := currentAdmin(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "授权 ID 无效")
		return
	}
	l, err := s.cfg.Licenses.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "授权不存在")
		return
	}
	if err := s.cfg.Licenses.Delete(id); err != nil {
		writeError(w, statusFor(err), "删除授权失败")
		return
	}
	_ = s.cfg.Licenses.AddAudit(admin.Username, "delete", l.MachineCode, "删除授权")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type extendLicenseRequest struct {
	Days       *int   `json:"days"`
	ValidUntil string `json:"valid_until"`
}

// extendLicense moves the expiry out by days (from today/until, cumulative) or
// sets an explicit date.
func (s *Server) extendLicense(w http.ResponseWriter, r *http.Request) {
	admin := currentAdmin(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "授权 ID 无效")
		return
	}
	var req extendLicenseRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	var detail string
	switch {
	case req.ValidUntil != "":
		t, err := time.Parse("2006-01-02", req.ValidUntil)
		if err != nil {
			writeError(w, http.StatusBadRequest, "日期格式应为 YYYY-MM-DD")
			return
		}
		if err := s.cfg.Licenses.SetValidUntil(id, t); err != nil {
			writeError(w, statusFor(err), "修改有效期失败")
			return
		}
		detail = "修改有效期至 " + req.ValidUntil
	case req.Days != nil && *req.Days > 0:
		if *req.Days > 3650 {
			writeError(w, http.StatusBadRequest, "授权天数需在 1-3650 之间")
			return
		}
		l, err := s.cfg.Licenses.Extend(id, *req.Days)
		if err != nil {
			writeError(w, statusFor(err), "延长有效期失败")
			return
		}
		detail = "延长 " + strconv.Itoa(*req.Days) + " 天，至 " + l.ValidUntil.Format("2006-01-02")
	default:
		writeError(w, http.StatusBadRequest, "缺少 days 或 valid_until")
		return
	}
	if l, err := s.cfg.Licenses.Get(id); err == nil {
		_ = s.cfg.Licenses.AddAudit(admin.Username, "extend", l.MachineCode, detail)
	}
	l, _ := s.cfg.Licenses.Get(id)
	writeJSON(w, http.StatusOK, licenseJSON(l))
}

func (s *Server) licenseStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.cfg.Licenses.Stats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取统计失败")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) listLicenseAudits(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.cfg.Licenses.ListAudits(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取审计日志失败")
		return
	}
	out := make([]map[string]any, 0, len(items))
	for i := range items {
		a := &items[i]
		out = append(out, map[string]any{
			"id": a.ID, "username": a.Username, "action": a.Action,
			"machineCode": a.MachineCode, "detail": a.Detail, "createdAt": a.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}
