package webapi

import (
	"net/http"
	"strings"
	"time"

	"SigxorOperations/internal/probe"
	"SigxorOperations/internal/storage"
)

type probeWriteRequest struct {
	AppID            *uint   `json:"appId"`
	Name             *string `json:"name"`
	Kind             *string `json:"kind"`
	Target           *string `json:"target"`
	Method           *string `json:"method"`
	ExpectedStatus   *int    `json:"expectedStatus"`
	TimeoutMs        *int    `json:"timeoutMs"`
	IntervalSec      *int    `json:"intervalSec"`
	FailureThreshold *int    `json:"failureThreshold"`
	Enabled          *bool   `json:"enabled"`
}

func (s *Server) listProbes(w http.ResponseWriter, r *http.Request) {
	page, per := pageParams(r)
	rows, total, err := s.cfg.Probes.ListPage(uintParam(r, "appId"), page, per)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取探针列表失败")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		items = append(items, probeJSON(&rows[i]))
	}
	writeJSON(w, http.StatusOK, listResponse(items, total, page, per))
}

func (s *Server) createProbe(w http.ResponseWriter, r *http.Request) {
	var req probeWriteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	if req.AppID == nil || req.Name == nil || req.Kind == nil || req.Target == nil {
		writeError(w, http.StatusBadRequest, "appId/name/kind/target 必填")
		return
	}
	if _, err := s.cfg.Apps.GetByID(*req.AppID); err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	appID := *req.AppID
	timeoutMs := s.cfg.Defaults.ProbeTimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 5000
	}
	p := &storage.Probe{
		AppID:            &appID,
		Name:             strings.TrimSpace(*req.Name),
		Kind:             strings.ToLower(strings.TrimSpace(*req.Kind)),
		Target:           strings.TrimSpace(*req.Target),
		Method:           "GET",
		TimeoutMs:        timeoutMs,
		IntervalSec:      60,
		FailureThreshold: 3,
		Enabled:          true,
	}
	if err := applyProbeRequest(p, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := probe.ValidateTarget(p.Kind, p.Target); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.cfg.Probes.Create(p); err != nil {
		writeError(w, statusFor(err), "创建探针失败")
		return
	}
	writeJSON(w, http.StatusCreated, probeJSON(p))
}

func (s *Server) getProbe(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "探针 ID 无效")
		return
	}
	p, err := s.cfg.Probes.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "探针不存在")
		return
	}
	writeJSON(w, http.StatusOK, probeJSON(p))
}

func (s *Server) updateProbe(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "探针 ID 无效")
		return
	}
	p, err := s.cfg.Probes.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "探针不存在")
		return
	}
	var req probeWriteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	if req.AppID != nil {
		if _, err := s.cfg.Apps.GetByID(*req.AppID); err != nil {
			writeError(w, statusFor(err), "应用不存在")
			return
		}
	}
	if err := applyProbeRequest(p, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := probe.ValidateTarget(p.Kind, p.Target); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updates := map[string]any{
		"app_id":            p.AppID,
		"name":              p.Name,
		"kind":              p.Kind,
		"target":            p.Target,
		"method":            p.Method,
		"expected_status":   p.ExpectedStatus,
		"timeout_ms":        p.TimeoutMs,
		"interval_sec":      p.IntervalSec,
		"failure_threshold": p.FailureThreshold,
		"enabled":           p.Enabled,
	}
	// Re-arm immediately after an edit so the UI shows a fresh result.
	updates["next_check_at"] = time.Now().UTC()
	updated, err := s.cfg.Probes.Update(id, updates)
	if err != nil {
		writeError(w, statusFor(err), "更新探针失败")
		return
	}
	writeJSON(w, http.StatusOK, probeJSON(updated))
}

func (s *Server) deleteProbe(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "探针 ID 无效")
		return
	}
	if err := s.cfg.Probes.Delete(id); err != nil {
		writeError(w, statusFor(err), "删除探针失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) checkProbe(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "探针 ID 无效")
		return
	}
	p, err := s.cfg.Probes.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "探针不存在")
		return
	}
	out := s.cfg.Runner.Check(r.Context(), p)
	updated, transition, err := s.cfg.Probes.RecordResult(p.ID, out.OK, out.StatusCode, out.LatencyMs, out.Error, time.Now().UTC())
	if err != nil {
		writeError(w, statusFor(err), "保存检查结果失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"probe":      probeJSON(updated),
		"transition": transition,
		"outcome": map[string]any{
			"ok":         out.OK,
			"statusCode": out.StatusCode,
			"latencyMs":  out.LatencyMs,
			"error":      out.Error,
		},
	})
}

func (s *Server) listProbeResults(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "探针 ID 无效")
		return
	}
	if _, err := s.cfg.Probes.Get(id); err != nil {
		writeError(w, statusFor(err), "探针不存在")
		return
	}
	since, err := parseTimeParam(r.URL.Query().Get("since"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, per := pageParams(r)
	rows, total, err := s.cfg.Probes.Results(id, since, page, per)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取检查结果失败")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		items = append(items, map[string]any{
			"id":         x.ID,
			"ok":         x.OK,
			"statusCode": x.StatusCode,
			"latencyMs":  x.LatencyMs,
			"error":      x.Error,
			"checkedAt":  x.CheckedAt,
		})
	}
	writeJSON(w, http.StatusOK, listResponse(items, total, page, per))
}

// applyProbeRequest copies optional fields onto p and validates ranges.
func applyProbeRequest(p *storage.Probe, req *probeWriteRequest) error {
	if req.AppID != nil {
		p.AppID = req.AppID
	}
	if req.Name != nil {
		p.Name = strings.TrimSpace(*req.Name)
	}
	if req.Kind != nil {
		p.Kind = strings.ToLower(strings.TrimSpace(*req.Kind))
	}
	if req.Target != nil {
		p.Target = strings.TrimSpace(*req.Target)
	}
	if req.Method != nil {
		m := strings.ToUpper(strings.TrimSpace(*req.Method))
		if m != "GET" && m != "HEAD" {
			return clientError("method 只支持 GET 或 HEAD")
		}
		p.Method = m
	}
	if req.ExpectedStatus != nil {
		if *req.ExpectedStatus != 0 && (*req.ExpectedStatus < 100 || *req.ExpectedStatus > 599) {
			return clientError("expectedStatus 必须是 0 或 100..599")
		}
		p.ExpectedStatus = *req.ExpectedStatus
	}
	if req.TimeoutMs != nil {
		if *req.TimeoutMs < 500 || *req.TimeoutMs > 60000 {
			return clientError("timeoutMs 必须在 500..60000 之间")
		}
		p.TimeoutMs = *req.TimeoutMs
	}
	if req.IntervalSec != nil {
		if *req.IntervalSec < 5 || *req.IntervalSec > 86400 {
			return clientError("intervalSec 必须在 5..86400 之间")
		}
		p.IntervalSec = *req.IntervalSec
	}
	if req.FailureThreshold != nil {
		if *req.FailureThreshold < 1 || *req.FailureThreshold > 20 {
			return clientError("failureThreshold 必须在 1..20 之间")
		}
		p.FailureThreshold = *req.FailureThreshold
	}
	if req.Enabled != nil {
		p.Enabled = *req.Enabled
	}
	if p.Name == "" {
		return clientError("name 不能为空")
	}
	return nil
}
