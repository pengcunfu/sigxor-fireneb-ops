package webapi

import (
	"errors"
	"net/http"
	"strings"

	"SigxorOperations/internal/agentproto"
	"SigxorOperations/internal/storage"
)

func metricRuleJSON(r *storage.MetricRule) map[string]any {
	var hostID any
	if r.HostID != nil {
		hostID = *r.HostID
	}
	return map[string]any{
		"id": r.ID, "name": r.Name, "hostId": hostID,
		"metric": r.Metric, "target": r.Target,
		"operator": r.Operator, "threshold": r.Threshold,
		"durationTicks": r.DurationTicks, "severity": r.Severity,
		"cooldownSec": r.CooldownSec, "notifyOnResolve": r.NotifyOnResolve,
		"enabled": r.Enabled, "createdAt": r.CreatedAt, "updatedAt": r.UpdatedAt,
	}
}

func (s *Server) listMetricRules(w http.ResponseWriter, r *http.Request) {
	items, err := s.cfg.MetricRules.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取规则失败")
		return
	}
	hosts, _ := s.cfg.Hosts.ListAll()
	hostNames := map[uint]string{}
	for i := range hosts {
		hostNames[hosts[i].ID] = hostLabel(&hosts[i])
	}
	out := make([]map[string]any, 0, len(items))
	for i := range items {
		m := metricRuleJSON(&items[i])
		if items[i].HostID != nil {
			m["hostName"] = hostNames[*items[i].HostID]
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// metricRuleRequest is the complete rule payload; create and update both use
// full-object semantics (hostId null means "all hosts").
type metricRuleRequest struct {
	Name            string  `json:"name"`
	HostID          *uint   `json:"hostId"`
	Metric          string  `json:"metric"`
	Target          string  `json:"target"`
	Operator        string  `json:"operator"`
	Threshold       float64 `json:"threshold"`
	DurationTicks   int     `json:"durationTicks"`
	Severity        string  `json:"severity"`
	CooldownSec     int     `json:"cooldownSec"`
	NotifyOnResolve *bool   `json:"notifyOnResolve"`
	Enabled         *bool   `json:"enabled"`
}

func (s *Server) createMetricRule(w http.ResponseWriter, r *http.Request) {
	var req metricRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	rule, err := s.validateMetricRule(&req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.cfg.MetricRules.Create(rule); err != nil {
		writeError(w, statusFor(err), "创建规则失败")
		return
	}
	writeJSON(w, http.StatusOK, metricRuleJSON(rule))
}

func (s *Server) updateMetricRule(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "规则 ID 无效")
		return
	}
	if _, err := s.cfg.MetricRules.Get(id); err != nil {
		writeError(w, statusFor(err), "规则不存在")
		return
	}
	var req metricRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	rule, err := s.validateMetricRule(&req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rule.ID = id
	updates := map[string]any{
		"name": rule.Name, "host_id": rule.HostID, "metric": rule.Metric, "target": rule.Target,
		"operator": rule.Operator, "threshold": rule.Threshold,
		"duration_ticks": rule.DurationTicks, "severity": rule.Severity,
		"cooldown_sec": rule.CooldownSec, "notify_on_resolve": rule.NotifyOnResolve,
		"enabled": rule.Enabled,
	}
	if err := s.cfg.MetricRules.Update(id, updates); err != nil {
		writeError(w, statusFor(err), "更新规则失败")
		return
	}
	fresh, _ := s.cfg.MetricRules.Get(id)
	writeJSON(w, http.StatusOK, metricRuleJSON(fresh))
}

func (s *Server) deleteMetricRule(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "规则 ID 无效")
		return
	}
	if err := s.cfg.MetricRules.Delete(id); err != nil {
		writeError(w, statusFor(err), "删除规则失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) validateMetricRule(req *metricRuleRequest) (*storage.MetricRule, error) {
	out := &storage.MetricRule{
		Name:          strings.TrimSpace(req.Name),
		HostID:        req.HostID,
		Metric:        strings.TrimSpace(req.Metric),
		Target:        strings.TrimSpace(req.Target),
		Operator:      strings.TrimSpace(req.Operator),
		Threshold:     req.Threshold,
		DurationTicks: req.DurationTicks,
		CooldownSec:   req.CooldownSec,
		Severity:      strings.TrimSpace(req.Severity),
	}
	if out.Name == "" {
		return nil, errors.New("规则名称不能为空")
	}
	if out.HostID != nil {
		if _, err := s.cfg.Hosts.Get(*out.HostID); err != nil {
			return nil, errors.New("绑定的服务器不存在")
		}
	}
	if !storage.ValidMetricName(out.Metric) {
		return nil, errors.New("不支持的指标名")
	}
	if !storage.ValidOperator(out.Operator) {
		return nil, errors.New("operator 只能是 gt/ge/lt/le")
	}
	if out.DurationTicks < 1 {
		out.DurationTicks = 1
	}
	if out.DurationTicks > 120 {
		return nil, errors.New("durationTicks 取值 1-120")
	}
	if out.Severity == "" {
		out.Severity = storage.SeverityWarning
	}
	if storage.SeverityRank(out.Severity) == 0 {
		return nil, errors.New("severity 只能是 info/warning/critical")
	}
	if out.CooldownSec < 0 {
		out.CooldownSec = 900
	}
	out.NotifyOnResolve = req.NotifyOnResolve == nil || *req.NotifyOnResolve
	out.Enabled = req.Enabled == nil || *req.Enabled
	return out, nil
}

// hookMetricEngine evaluates rules after a successful agent report.
func (s *Server) hookMetricEngine(hostID uint, snap *agentproto.Snapshot) {
	if s.cfg.MetricEngine != nil {
		s.cfg.MetricEngine.Evaluate(hostID, snap)
	}
}
