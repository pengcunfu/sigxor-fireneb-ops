// Package metricalert evaluates threshold rules over agent-reported metrics.
// The state machine is adapted from the archived monitor project: per
// rule×host×target breach counting, one firing per breach episode, resolve
// notifications when the metric comes back.
package metricalert

import (
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"SigxorOperations/internal/agentproto"
	"SigxorOperations/internal/storage"
)

// Engine evaluates enabled rules on every agent report. Rules are cached and
// refreshed when the underlying rows change (max UpdatedAt sentinel).
type Engine struct {
	Rules  *storage.MetricRuleStore
	Hosts  *storage.HostStore
	Events *storage.EventStore
	Log    *slog.Logger

	mu         sync.Mutex
	states     map[string]*ruleState
	rules      []storage.MetricRule
	sentinel   string
	lastReload time.Time
}

type ruleState struct {
	firing   bool
	breaches int
	lastFire time.Time
}

// Evaluate runs all matching rules against one snapshot. Safe for concurrent
// reports; event inserts happen outside the lock.
func (e *Engine) Evaluate(hostID uint, snap *agentproto.Snapshot) {
	if e == nil || snap == nil {
		return
	}
	rules := e.loadRules()
	now := time.Now().UTC()
	type firing struct {
		rule   *storage.MetricRule
		target string
		value  float64
	}
	var fires, resolves []firing

	e.mu.Lock()
	if e.states == nil {
		e.states = map[string]*ruleState{}
	}
	for i := range rules {
		rule := &rules[i]
		if rule.HostID != nil && *rule.HostID != hostID {
			continue
		}
		for _, m := range matchMetric(snap, rule.Metric, rule.Target) {
			key := fmt.Sprintf("%d:%d:%s", rule.ID, hostID, m.target)
			st := e.states[key]
			if st == nil {
				st = &ruleState{}
				e.states[key] = st
			}
			breached := compare(m.value, rule.Operator, rule.Threshold)
			if breached {
				st.breaches++
			} else {
				st.breaches = 0
			}
			ticks := rule.DurationTicks
			if ticks <= 0 {
				ticks = 1
			}
			switch {
			case breached && !st.firing && st.breaches >= ticks:
				st.firing = true
				st.lastFire = now
				fires = append(fires, firing{rule, m.target, m.value})
			case !breached && st.firing:
				st.firing = false
				if rule.NotifyOnResolve {
					resolves = append(resolves, firing{rule, m.target, m.value})
				}
			}
		}
	}
	e.mu.Unlock()

	for _, f := range fires {
		e.record(hostID, f.rule, storage.EventMetricFiring, f.rule.Severity, f.target, f.value, now)
	}
	for _, f := range resolves {
		e.record(hostID, f.rule, storage.EventMetricResolved, storage.SeverityInfo, f.target, f.value, now)
	}
}

// record inserts the event; best-effort, a failed insert must not break
// ingestion.
func (e *Engine) record(hostID uint, rule *storage.MetricRule, kind, severity, target string, value float64, now time.Time) {
	name := ""
	if h, err := e.Hosts.Get(hostID); err == nil && h.Name != "" {
		name = h.Name
	} else if err == nil {
		name = h.Hostname
	}
	verb := "触发"
	if kind == storage.EventMetricResolved {
		verb = "恢复"
	}
	title := fmt.Sprintf("指标告警%s: %s (%s)", verb, rule.Name, name)
	msg := fmt.Sprintf("%s 当前值 %s %s 阈值 %s",
		metricLabel(rule.Metric, target), strconv.FormatFloat(value, 'f', 2, 64),
		operatorLabel(rule.Operator), strconv.FormatFloat(rule.Threshold, 'f', 2, 64))
	ev := &storage.Event{
		HostID:    &hostID,
		Kind:      kind,
		Severity:  severity,
		Title:     title,
		Message:   msg,
		CreatedAt: now,
	}
	if err := e.Events.Create(ev); err != nil {
		e.Log.Error("metricalert: create event", "rule", rule.ID, "err", err)
	}
}

// loadRules returns the enabled rules, reloading when the table changed.
func (e *Engine) loadRules() []storage.MetricRule {
	e.mu.Lock()
	defer e.mu.Unlock()
	if time.Since(e.lastReload) < 30*time.Second && e.rules != nil {
		return e.rules
	}
	sentinel := e.Rules.Sentinel()
	if sentinel == e.sentinel && e.rules != nil {
		e.lastReload = time.Now()
		return e.rules
	}
	rules, err := e.Rules.ListEnabled()
	if err != nil {
		e.Log.Error("metricalert: list rules", "err", err)
		if e.rules != nil {
			return e.rules
		}
		return nil
	}
	e.rules = rules
	e.sentinel = sentinel
	e.lastReload = time.Now()
	return e.rules
}

type matched struct {
	target string
	value  float64
}

// matchMetric extracts (target, value) pairs for one metric from a snapshot.
func matchMetric(snap *agentproto.Snapshot, metric, target string) []matched {
	switch metric {
	case "cpu_usage":
		return []matched{{"", snap.CPUUsage}}
	case "mem_usage":
		return []matched{{"", snap.MemUsagePct}}
	case "load1":
		return []matched{{"", snap.Load1}}
	case "load5":
		return []matched{{"", snap.Load5}}
	case "load15":
		return []matched{{"", snap.Load15}}
	case "net_rx_bps":
		return []matched{{"", float64(snap.NetRxBps)}}
	case "net_tx_bps":
		return []matched{{"", float64(snap.NetTxBps)}}
	case "disk_used_percent":
		var out []matched
		for _, d := range snap.Disks {
			if target == "" || d.Mount == target {
				out = append(out, matched{d.Mount, d.UsedPct})
			}
		}
		return out
	}
	return nil
}

func compare(v float64, op string, threshold float64) bool {
	switch op {
	case "gt":
		return v > threshold
	case "ge":
		return v >= threshold
	case "lt":
		return v < threshold
	case "le":
		return v <= threshold
	}
	return false
}

func operatorLabel(op string) string {
	switch op {
	case "gt":
		return ">"
	case "ge":
		return "≥"
	case "lt":
		return "<"
	case "le":
		return "≤"
	}
	return op
}

func metricLabel(metric, target string) string {
	labels := map[string]string{
		"cpu_usage": "CPU 使用率", "mem_usage": "内存使用率",
		"load1": "负载 load1", "load5": "负载 load5", "load15": "负载 load15",
		"net_rx_bps": "下行流量", "net_tx_bps": "上行流量",
		"disk_used_percent": "磁盘使用率",
	}
	l := labels[metric]
	if metric == "disk_used_percent" && target != "" {
		l += " " + target
	}
	if l == "" {
		l = metric
	}
	return l
}
