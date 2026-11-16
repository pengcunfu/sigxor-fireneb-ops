package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"databak/internal/agentproto"
	"databak/internal/storage"
)

// --- agent API (X-Agent-Key) ---// requireAgentKey authenticates an agent the same way requireAPIKey
// authenticates an app, but against the AgentKey store so the two credential
// types stay separate.
func (s *Server) requireAgentKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get("X-Agent-Key")
		if raw == "" {
			writeError(w, http.StatusUnauthorized, "缺少 X-Agent-Key")
			return
		}
		host, _, err := s.cfg.AgentKeys.Authenticate(raw)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "Agent Key 无效或已吊销")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), hostCtxKey, host)))
	}
}

func currentHost(r *http.Request) *storage.Host {
	h, _ := r.Context().Value(hostCtxKey).(*storage.Host)
	return h
}

// agentReport ingests one full agent report.
func (s *Server) agentReport(w http.ResponseWriter, r *http.Request) {
	host := currentHost(r)
	var rep agentproto.Report
	if err := decodeJSON(r, &rep); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	if strings.TrimSpace(rep.MachineID) == "" {
		writeError(w, http.StatusBadRequest, "machineId 不能为空")
		return
	}
	if rep.PublicIP == "" {
		rep.PublicIP = clientIP(r)
		// In desktop mode every agent arrives through the local SSH tunnel,
		// so the TCP peer is 127.0.0.1. Report the address the operator used
		// to register the server instead of a meaningless loopback IP.
		if s.cfg.Desktop && host.SSHHost != "" && isLoopbackIP(rep.PublicIP) {
			rep.PublicIP = host.SSHHost
		}
	}
	h, transition, err := s.cfg.Hosts.Report(host.ID, &rep, time.Now().UTC())
	if err != nil {
		writeError(w, statusFor(err), "保存上报数据失败")
		return
	}
	s.hookMetricEngine(h.ID, &rep.Snapshot)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"hostId":     h.ID,
		"status":     h.Status,
		"transition": transition,
	})
}

// agentConfig lets the agent pick up server-side overrides (reserved; the
// agent falls back to its local config when the endpoint returns nothing).
func (s *Server) agentConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{})
}

// --- admin API (JWT) ---

func (s *Server) listHosts(w http.ResponseWriter, r *http.Request) {
	page, per := pageParams(r)
	items, total, err := s.cfg.Hosts.ListPage(storage.HostFilter{
		Status: r.URL.Query().Get("status"),
		Query:  r.URL.Query().Get("q"),
		Page:   page,
		Per:    per,
	})
	if err != nil {
		writeError(w, statusFor(err), "读取服务器列表失败")
		return
	}
	hosts := make([]map[string]any, 0, len(items))
	for i := range items {
		hosts = append(hosts, s.hostJSON(&items[i]))
	}
	writeJSON(w, http.StatusOK, listResponse(hosts, total, page, per))
}

type createHostRequest struct {
	Name            string   `json:"name"`
	Note            string   `json:"note"`
	Tags            []string `json:"tags"`
	OfflineAfterSec int      `json:"offlineAfterSec"`
	SSHHost         string   `json:"sshHost"`
	SSHPort         int      `json:"sshPort"`
	SSHUser         string   `json:"sshUser"`
	SSHPassword     string   `json:"sshPassword"`
	SSHPrivateKey   string   `json:"sshPrivateKey"`
}

func (s *Server) createHost(w http.ResponseWriter, r *http.Request) {
	var req createHostRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "服务器名称不能为空")
		return
	}
	ssh, err := s.buildHostSSH(req.SSHHost, req.SSHPort, req.SSHUser, req.SSHPassword, req.SSHPrivateKey)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h, err := s.cfg.Hosts.Create(truncateRunes(req.Name, 128), req.Note, tagsToJSON(req.Tags), req.OfflineAfterSec, ssh)
	if err != nil {
		writeError(w, statusFor(err), "创建服务器失败")
		return
	}
	writeJSON(w, http.StatusOK, s.hostJSON(h))
}

// buildHostSSH validates the optional SSH block and seals the credentials
// before they reach storage. An empty SSH host means "not configured".
func (s *Server) buildHostSSH(host string, port int, user, password, privateKey string) (storage.HostSSH, error) {
	ssh := storage.HostSSH{
		Host: strings.TrimSpace(host),
		User: strings.TrimSpace(user),
	}
	if ssh.Host == "" {
		return storage.HostSSH{}, nil
	}
	if ssh.User == "" {
		return storage.HostSSH{}, errors.New("SSH 用户名不能为空")
	}
	if port == 0 {
		port = 22
	}
	if port < 1 || port > 65535 {
		return storage.HostSSH{}, errors.New("SSH 端口必须在 1 到 65535 之间")
	}
	if password == "" && privateKey == "" {
		return storage.HostSSH{}, errors.New("SSH 密码和私钥至少填写一项")
	}
	ssh.Port = port
	sealedPassword, err := s.secrets.Seal(password)
	if err != nil {
		return storage.HostSSH{}, errors.New("SSH 密码加密失败")
	}
	sealedKey, err := s.secrets.Seal(privateKey)
	if err != nil {
		return storage.HostSSH{}, errors.New("SSH 私钥加密失败")
	}
	ssh.Password = sealedPassword
	ssh.PrivateKey = sealedKey
	return ssh, nil
}

func (s *Server) getHost(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	h, err := s.cfg.Hosts.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "服务器不存在")
		return
	}
	out := s.hostJSON(h)
	if snap, err := s.cfg.Hosts.LatestSnapshot(id); err == nil {
		out["latestSnapshot"] = snapshotJSON(snap)
	}
	writeJSON(w, http.StatusOK, out)
}

type updateHostRequest struct {
	Name            *string   `json:"name"`
	Note            *string   `json:"note"`
	Tags            *[]string `json:"tags"`
	OfflineAfterSec *int      `json:"offlineAfterSec"`
	Enabled         *bool     `json:"enabled"`
}

func (s *Server) updateHost(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	var req updateHostRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	in := storage.HostUpdate{OfflineAfterSec: req.OfflineAfterSec, Enabled: req.Enabled}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			writeError(w, http.StatusBadRequest, "服务器名称不能为空")
			return
		}
		in.Name = &name
	}
	if req.Note != nil {
		in.Note = req.Note
	}
	if req.Tags != nil {
		tags := tagsToJSON(*req.Tags)
		in.Tags = &tags
	}
	if err := s.cfg.Hosts.Update(id, in); err != nil {
		writeError(w, statusFor(err), "更新服务器失败")
		return
	}
	h, err := s.cfg.Hosts.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "服务器不存在")
		return
	}
	writeJSON(w, http.StatusOK, s.hostJSON(h))
}

// archiveHost disables the host; its history is kept.
func (s *Server) archiveHost(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	disabled := false
	if err := s.cfg.Hosts.Update(id, storage.HostUpdate{Enabled: &disabled}); err != nil {
		writeError(w, statusFor(err), "停用服务器失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) listHostKeys(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	keys, err := s.cfg.AgentKeys.List(id)
	if err != nil {
		writeError(w, statusFor(err), "读取密钥失败")
		return
	}
	items := make([]map[string]any, 0, len(keys))
	for i := range keys {
		items = append(items, agentKeyJSON(&keys[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createHostKey(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	if _, err := s.cfg.Hosts.Get(id); err != nil {
		writeError(w, statusFor(err), "服务器不存在")
		return
	}
	plain, k, err := s.cfg.AgentKeys.Create(id)
	if err != nil {
		writeError(w, statusFor(err), "创建密钥失败")
		return
	}
	out := agentKeyJSON(k)
	out["key"] = plain // shown exactly once
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) revokeHostKey(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	keyID, err := parseID(r, "keyId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "密钥 ID 无效")
		return
	}
	if err := s.cfg.AgentKeys.Revoke(id, keyID); err != nil {
		writeError(w, statusFor(err), "吊销密钥失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// hostHistory serves the downsampled metric series for one host.
// metric: cpu_usage | mem_usage | load1 | net_rx_bps | net_tx_bps |
// disk_used_percent (target = mount point)
func (s *Server) hostHistory(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	if _, err := s.cfg.Hosts.Get(id); err != nil {
		writeError(w, statusFor(err), "服务器不存在")
		return
	}
	metric := r.URL.Query().Get("metric")
	if metric == "" {
		writeError(w, http.StatusBadRequest, "缺少 metric 参数")
		return
	}
	target := r.URL.Query().Get("target")
	to := time.Now().UTC()
	if v := r.URL.Query().Get("to"); v != "" {
		t, err := parseTimeParam(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if t != nil {
			to = *t
		}
	}
	from := to.Add(-24 * time.Hour)
	if v := r.URL.Query().Get("from"); v != "" {
		t, err := parseTimeParam(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if t != nil {
			from = *t
		}
	}
	if from.After(to) {
		from, to = to, from
	}
	rows, err := s.cfg.Hosts.Snapshots(id, from, to)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取历史数据失败")
		return
	}
	points := downsampleSnapshots(rows, metric, target, 1000)
	writeJSON(w, http.StatusOK, map[string]any{
		"metric": metric,
		"target": target,
		"from":   from,
		"to":     to,
		"points": points,
	})
}

func (s *Server) hostProcesses(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	var ts time.Time
	if v := r.URL.Query().Get("ts"); v != "" {
		t, err := parseTimeParam(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if t != nil {
			ts = *t
		}
	}
	rows, err := s.cfg.Hosts.ProcessesAt(id, ts)
	if err != nil {
		if err == storage.ErrNotFound {
			writeJSON(w, http.StatusOK, listResponse([]any{}, 0, 1, 50))
			return
		}
		writeError(w, http.StatusInternalServerError, "读取进程数据失败")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		p := &rows[i]
		items = append(items, map[string]any{
			"pid": p.PID, "name": p.Name, "user": p.User,
			"cpuPercent": p.CPUPercent, "memPercent": p.MemPercent,
			"memRss": p.MemRSS, "state": p.State, "cmdline": p.Cmdline, "ts": p.Ts,
		})
	}
	writeJSON(w, http.StatusOK, listResponse(items, int64(len(items)), 1, len(items)+1))
}

func (s *Server) hostProcessNames(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	names, err := s.cfg.Hosts.ProcessNames(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取进程名失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": names})
}

func (s *Server) hostServices(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	var ts time.Time
	if v := r.URL.Query().Get("ts"); v != "" {
		t, err := parseTimeParam(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if t != nil {
			ts = *t
		}
	}
	state := r.URL.Query().Get("state")
	rows, err := s.cfg.Hosts.ServicesAt(id, ts)
	if err != nil {
		if err == storage.ErrNotFound {
			writeJSON(w, http.StatusOK, listResponse([]any{}, 0, 1, 50))
			return
		}
		writeError(w, http.StatusInternalServerError, "读取服务数据失败")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		sv := &rows[i]
		if state == "active" && !sv.IsActive {
			continue
		}
		if state == "inactive" && sv.IsActive {
			continue
		}
		items = append(items, map[string]any{
			"name": sv.Name, "description": sv.Description,
			"activeState": sv.ActiveState, "isActive": sv.IsActive,
			"enabled": sv.Enabled, "mainPid": sv.MainPID, "exitCode": sv.ExitCode, "ts": sv.Ts,
		})
	}
	writeJSON(w, http.StatusOK, listResponse(items, int64(len(items)), 1, len(items)+1))
}

func (s *Server) hostServiceNames(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	names, err := s.cfg.Hosts.ServiceNames(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取服务名失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": names})
}

// --- JSON projections ---

func (s *Server) hostJSON(h *storage.Host) map[string]any {
	tags := []string{}
	if h.Tags != "" {
		_ = jsonUnmarshal(h.Tags, &tags)
	}
	out := map[string]any{
		"id":               h.ID,
		"machineId":        h.MachineID,
		"hostname":         h.Hostname,
		"name":             h.Name,
		"os":               h.OS,
		"osVersion":        h.OSVersion,
		"arch":             h.Arch,
		"agentVersion":     h.AgentVersion,
		"publicIp":         h.PublicIP,
		"cpuCores":         h.CPUCores,
		"memTotal":         h.MemTotal,
		"tags":             tags,
		"enabled":          h.Enabled,
		"status":           h.Status,
		"offlineAfterSec":  h.OfflineAfterSec,
		"lastReportAt":     h.LastReportAt,
		"firstSeenAt":      h.FirstSeenAt,
		"note":             h.Note,
		"sshHost":          h.SSHHost,
		"sshPort":          h.SSHPort,
		"sshUser":          h.SSHUser,
		"hasSshPassword":   h.SSHPassword != "",
		"hasSshPrivateKey": h.SSHPrivateKey != "",
		"createdAt":        h.CreatedAt,
		"updatedAt":        h.UpdatedAt,
	}
	if s.cfg.Desktop && h.SSHHost != "" {
		// Desktop builds tell the UI whether the reverse SSH tunnel is up and
		// which loopback URL the remote agent should report to.
		state, errMsg := "", ""
		if s.cfg.TunnelStatus != nil {
			state, errMsg = s.cfg.TunnelStatus(h.ID)
		}
		out["tunnelState"] = state
		if errMsg != "" {
			out["tunnelError"] = errMsg
		}
		if s.cfg.AgentServerURL != nil {
			if url := s.cfg.AgentServerURL(h.ID); url != "" {
				out["agentServerUrl"] = url
			}
		}
	}
	return out
}

func snapshotJSON(snap *storage.HostSnapshot) map[string]any {
	return map[string]any{
		"ts": snap.Ts, "cpuUsage": snap.CPUUsage, "cpuCores": snap.CPUCores,
		"load1": snap.Load1, "load5": snap.Load5, "load15": snap.Load15,
		"memTotal": snap.MemTotal, "memUsed": snap.MemUsed, "memAvail": snap.MemAvail,
		"memUsagePct": snap.MemUsagePct, "swapTotal": snap.SwapTotal, "swapUsed": snap.SwapUsed,
		"disks": rawJSON(snap.Disks), "diskIO": rawJSON(snap.DiskIO), "nics": rawJSON(snap.Nics),
		"netRxBps": snap.NetRxBps, "netTxBps": snap.NetTxBps, "uptimeSec": snap.UptimeSec,
	}
}

func agentKeyJSON(k *storage.AgentKey) map[string]any {
	return map[string]any{
		"id": k.ID, "hostId": k.HostID, "prefix": k.Prefix,
		"lastUsedAt": k.LastUsedAt, "revokedAt": k.RevokedAt, "createdAt": k.CreatedAt,
	}
}

// clientIP prefers the last X-Forwarded-For hop (the one Nginx appends), then
// falls back to the remote address.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func isLoopbackIP(raw string) bool {
	ip := net.ParseIP(strings.TrimSpace(raw))
	return ip != nil && ip.IsLoopback()
}

// tagsToJSON marshals a tag list into the column format used by App and Host.
func tagsToJSON(tags []string) string {
	cleaned := make([]string, 0, len(tags))
	for _, t := range tags {
		if t = strings.TrimSpace(t); t != "" {
			cleaned = append(cleaned, t)
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	b, err := json.Marshal(cleaned)
	if err != nil {
		return ""
	}
	return string(b)
}

func jsonUnmarshal(s string, v any) error {
	return json.Unmarshal([]byte(s), v)
}

// hostLabel prefers the display name, falling back to the hostname.
func hostLabel(h *storage.Host) string {
	if h.Name != "" {
		return h.Name
	}
	return h.Hostname
}

// downsampleSnapshots extracts one metric series and averages it into at most
// maxPoints buckets (same algorithm as monitor's downsample).
func downsampleSnapshots(rows []storage.HostSnapshot, metric, target string, maxPoints int) []map[string]any {
	type pt struct {
		Ts time.Time
		V  float64
	}
	pts := make([]pt, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		var v float64
		switch metric {
		case "cpu_usage":
			v = row.CPUUsage
		case "mem_usage":
			v = row.MemUsagePct
		case "load1":
			v = row.Load1
		case "load5":
			v = row.Load5
		case "load15":
			v = row.Load15
		case "net_rx_bps":
			v = float64(row.NetRxBps)
		case "net_tx_bps":
			v = float64(row.NetTxBps)
		case "disk_used_percent":
			var disks []agentproto.DiskUsage
			if row.Disks == "" || jsonUnmarshal(row.Disks, &disks) != nil {
				continue
			}
			found := false
			for _, d := range disks {
				if target == "" || d.Mount == target {
					v = d.UsedPct
					found = true
					break
				}
			}
			if !found {
				continue
			}
		default:
			return []map[string]any{}
		}
		pts = append(pts, pt{Ts: row.Ts, V: v})
	}
	n := len(pts)
	if n == 0 {
		return []map[string]any{}
	}
	step := 1
	if n > maxPoints {
		step = (n + maxPoints - 1) / maxPoints
	}
	out := make([]map[string]any, 0, n/step+1)
	for i := 0; i < n; i += step {
		end := i + step
		if end > n {
			end = n
		}
		sum := 0.0
		for j := i; j < end; j++ {
			sum += pts[j].V
		}
		out = append(out, map[string]any{
			"ts":    pts[i].Ts,
			"value": sum / float64(end-i),
		})
	}
	return out
}
