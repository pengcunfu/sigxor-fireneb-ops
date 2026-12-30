package storage

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"SigxorOperations/internal/agentproto"
	"gorm.io/gorm"
)

// HostFilter selects the host list.
type HostFilter struct {
	Status string
	Query  string
	Page   int
	Per    int
}

type HostStore struct{ db *gorm.DB }

func NewHostStore(db *gorm.DB) *HostStore { return &HostStore{db: db} }

// HostSSH is the SSH connection info captured when a host is created.
// Password/PrivateKey are already sealed by the caller; the store never
// handles plaintext credentials.
type HostSSH struct {
	Host       string
	Port       int
	User       string
	Password   string
	PrivateKey string
}

// Create registers a host manually (before its agent ever reports). The agent
// fills in the machine fingerprint on first contact.
func (s *HostStore) Create(name, note, tags string, offlineAfterSec int, ssh HostSSH) (*Host, error) {
	if offlineAfterSec != 0 && offlineAfterSec < 30 {
		return nil, ErrInvalid
	}
	if ssh.Host != "" && ssh.Port == 0 {
		ssh.Port = 22
	}
	h := &Host{
		Name:            name,
		Note:            note,
		Tags:            tags,
		Hostname:        name,
		MachineID:       "pending-" + randomHex(8),
		Enabled:         true,
		Status:          HostUnknown,
		OfflineAfterSec: offlineAfterSec,
		SSHHost:         ssh.Host,
		SSHPort:         ssh.Port,
		SSHUser:         ssh.User,
		SSHPassword:     ssh.Password,
		SSHPrivateKey:   ssh.PrivateKey,
		FirstSeenAt:     time.Now().UTC(),
	}
	if err := s.db.Create(h).Error; err != nil {
		return nil, err
	}
	return h, nil
}

func (s *HostStore) Get(id uint) (*Host, error) {
	var h Host
	if err := s.db.First(&h, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &h, nil
}

func (s *HostStore) ListPage(f HostFilter) ([]Host, int64, error) {
	f.Page, f.Per = NormalizePage(f.Page, f.Per)
	q := s.db.Model(&Host{})
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Query != "" {
		like := "%" + f.Query + "%"
		q = q.Where("name LIKE ? OR hostname LIKE ? OR public_ip LIKE ?", like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []Host
	if err := q.Order("status ASC, name ASC, id ASC").
		Offset((f.Page - 1) * f.Per).Limit(f.Per).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *HostStore) ListAll() ([]Host, error) {
	var items []Host
	err := s.db.Order("name ASC").Find(&items).Error
	return items, err
}

type HostUpdate struct {
	Name            *string
	Tags            *string
	Note            *string
	OfflineAfterSec *int
	Enabled         *bool
}

func (s *HostStore) Update(id uint, in HostUpdate) error {
	updates := map[string]any{}
	if in.Name != nil {
		updates["name"] = *in.Name
	}
	if in.Tags != nil {
		updates["tags"] = *in.Tags
	}
	if in.Note != nil {
		updates["note"] = *in.Note
	}
	if in.OfflineAfterSec != nil {
		if *in.OfflineAfterSec != 0 && *in.OfflineAfterSec < 30 {
			return ErrInvalid
		}
		updates["offline_after_sec"] = *in.OfflineAfterSec
	}
	if in.Enabled != nil {
		updates["enabled"] = *in.Enabled
	}
	if len(updates) == 0 {
		return nil
	}
	res := s.db.Model(&Host{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// Report applies one agent report inside a transaction: host identity is
// upserted, the snapshot/process/service rows are inserted, and an
// offline→online recovery produces a host_online event. Server time wins over
// the agent clock.
func (s *HostStore) Report(hostID uint, rep *agentproto.Report, now time.Time) (*Host, string, error) {
	if rep == nil || rep.MachineID == "" {
		return nil, "", ErrInvalid
	}
	snap := rep.Snapshot
	var out Host
	transition := ""
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var h Host
		if err := tx.First(&h, hostID).Error; err != nil {
			return err
		}
		// A key belongs to one host; if the fingerprint changes (reinstall)
		// accept it but only when no other host owns it.
		var clash int64
		if err := tx.Model(&Host{}).Where("machine_id = ? AND id <> ?", rep.MachineID, hostID).
			Count(&clash).Error; err != nil {
			return err
		}
		if clash > 0 {
			return ErrConflict
		}

		if h.Status == HostOffline {
			transition = EventHostOnline
		}
		updates := map[string]any{
			"machine_id":     rep.MachineID,
			"hostname":       firstNonEmpty(rep.Hostname, h.Hostname),
			"os":             rep.OS,
			"os_version":     rep.OSVersion,
			"arch":           rep.Arch,
			"agent_version":  rep.AgentVersion,
			"public_ip":      rep.PublicIP,
			"cpu_cores":      snap.CPUCores,
			"mem_total":      snap.MemTotal,
			"status":         HostOnline,
			"last_report_at": now,
		}
		if err := tx.Model(&Host{}).Where("id = ?", hostID).Updates(updates).Error; err != nil {
			return err
		}
		if transition != "" {
			if err := createHostEvent(tx, hostID, EventHostOnline, SeverityInfo,
				"服务器上线: "+hostLabel(&h), "agent 恢复上报", now); err != nil {
				return err
			}
		}

		row := HostSnapshot{
			HostID:      hostID,
			Ts:          now,
			CPUUsage:    snap.CPUUsage,
			CPUCores:    snap.CPUCores,
			Load1:       snap.Load1,
			Load5:       snap.Load5,
			Load15:      snap.Load15,
			MemTotal:    snap.MemTotal,
			MemUsed:     snap.MemUsed,
			MemAvail:    snap.MemAvail,
			MemUsagePct: snap.MemUsagePct,
			SwapTotal:   snap.SwapTotal,
			SwapUsed:    snap.SwapUsed,
			NetRxBps:    snap.NetRxBps,
			NetTxBps:    snap.NetTxBps,
			UptimeSec:   snap.UptimeSec,
		}
		var err error
		if row.Disks, err = marshalJSON(snap.Disks); err != nil {
			return err
		}
		if row.DiskIO, err = marshalJSON(snap.DiskIO); err != nil {
			return err
		}
		if row.Nics, err = marshalJSON(snap.Nics); err != nil {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}

		nowProcs := len(rep.Processes)
		if nowProcs > 100 {
			nowProcs = 100
		}
		for i := 0; i < nowProcs; i++ {
			p := rep.Processes[i]
			if err := tx.Create(&HostProcess{
				HostID: hostID, Ts: now, PID: p.PID, Name: truncate(p.Name, 255),
				User: truncate(p.User, 128), CPUPercent: p.CPUPercent, MemPercent: p.MemPercent,
				MemRSS: p.MemRSS, State: truncate(p.State, 32), Cmdline: truncate(p.Cmdline, 256),
			}).Error; err != nil {
				return err
			}
		}
		nowSvcs := len(rep.Services)
		if nowSvcs > 300 {
			nowSvcs = 300
		}
		for i := 0; i < nowSvcs; i++ {
			sv := rep.Services[i]
			if err := tx.Create(&HostService{
				HostID: hostID, Ts: now, Name: truncate(sv.Name, 255),
				Description: truncate(sv.Description, 512), ActiveState: truncate(sv.ActiveState, 32),
				IsActive: sv.IsActive, Enabled: sv.Enabled, MainPID: sv.MainPID, ExitCode: sv.ExitCode,
			}).Error; err != nil {
				return err
			}
		}

		h.Status = HostOnline
		h.LastReportAt = &now
		out = h
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return &out, transition, nil
}

// ListOffline returns enabled hosts whose status is not yet offline and whose
// last report is older than their own offline threshold.
func (s *HostStore) ListOffline(now time.Time) ([]Host, error) {
	var rows []Host
	if err := s.db.Where("enabled = ? AND status <> ?", true, HostOffline).Find(&rows).Error; err != nil {
		return nil, err
	}
	var items []Host
	for _, h := range rows {
		if h.LastReportAt == nil {
			continue // never reported; stays "unknown" without alerting
		}
		timeout := time.Duration(h.OfflineAfterSec) * time.Second
		if h.LastReportAt.Before(now.Add(-timeout)) {
			items = append(items, h)
		}
	}
	return items, nil
}

// MarkOffline flips one host to offline (CAS against a report landing
// mid-scan) and records a host_offline event.
func (s *HostStore) MarkOffline(id uint, now time.Time) (bool, error) {
	changed := false
	err := s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Host{}).
			Where("id = ? AND status <> ?", id, HostOffline).
			Update("status", HostOffline)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		changed = true
		var h Host
		if err := tx.First(&h, id).Error; err != nil {
			return err
		}
		return createHostEvent(tx, id, EventHostOffline, SeverityCritical,
			"服务器掉线: "+hostLabel(&h), "agent 超过设定时间未上报", now)
	})
	return changed, err
}

func (s *HostStore) CountByStatus() (map[string]int64, error) {
	type row struct {
		Status string
		N      int64
	}
	var rows []row
	if err := s.db.Model(&Host{}).Select("status, COUNT(*) AS n").Group("status").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]int64{HostOnline: 0, HostOffline: 0, HostUnknown: 0}
	for _, r := range rows {
		out[r.Status] = r.N
	}
	return out, nil
}

func (s *HostStore) Count() (int64, error) {
	var n int64
	err := s.db.Model(&Host{}).Count(&n).Error
	return n, err
}

// --- snapshots / processes / services ---

func (s *HostStore) LatestSnapshot(hostID uint) (*HostSnapshot, error) {
	var row HostSnapshot
	err := s.db.Where("host_id = ?", hostID).Order("ts DESC, id DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// Snapshots returns raw rows for a time range, ascending.
func (s *HostStore) Snapshots(hostID uint, from, to time.Time) ([]HostSnapshot, error) {
	var rows []HostSnapshot
	err := s.db.Where("host_id = ? AND ts >= ? AND ts <= ?", hostID, from, to).
		Order("ts ASC").Find(&rows).Error
	return rows, err
}

// ProcessesAt returns the process rows of one sample. ts=0 selects the latest
// sample.
func (s *HostStore) ProcessesAt(hostID uint, ts time.Time) ([]HostProcess, error) {
	if ts.IsZero() {
		var latest HostProcess
		err := s.db.Where("host_id = ?", hostID).Order("ts DESC").First(&latest).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		ts = latest.Ts
	}
	var rows []HostProcess
	err := s.db.Where("host_id = ? AND ts = ?", hostID, ts).Order("cpu_percent DESC").Find(&rows).Error
	return rows, err
}

func (s *HostStore) ProcessNames(hostID uint) ([]string, error) {
	var names []string
	err := s.db.Model(&HostProcess{}).Where("host_id = ?", hostID).
		Distinct("name").Order("name").Limit(500).Pluck("name", &names).Error
	return names, err
}

// ServicesAt returns the service rows of one sample. ts=0 selects the latest
// sample.
func (s *HostStore) ServicesAt(hostID uint, ts time.Time) ([]HostService, error) {
	if ts.IsZero() {
		var latest HostService
		err := s.db.Where("host_id = ?", hostID).Order("ts DESC").First(&latest).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		ts = latest.Ts
	}
	var rows []HostService
	err := s.db.Where("host_id = ? AND ts = ?", hostID, ts).Order("name").Find(&rows).Error
	return rows, err
}

func (s *HostStore) ServiceNames(hostID uint) ([]string, error) {
	var names []string
	err := s.db.Model(&HostService{}).Where("host_id = ?", hostID).
		Distinct("name").Order("name").Limit(500).Pluck("name", &names).Error
	return names, err
}

// PruneSnapshots/PruneProcesses/PruneServices delete rows older than cutoff.
func (s *HostStore) PruneSnapshots(cutoff time.Time) (int64, error) {
	res := s.db.Where("ts < ?", cutoff).Delete(&HostSnapshot{})
	return res.RowsAffected, res.Error
}

func (s *HostStore) PruneProcesses(cutoff time.Time) (int64, error) {
	res := s.db.Where("ts < ?", cutoff).Delete(&HostProcess{})
	return res.RowsAffected, res.Error
}

func (s *HostStore) PruneServices(cutoff time.Time) (int64, error) {
	res := s.db.Where("ts < ?", cutoff).Delete(&HostService{})
	return res.RowsAffected, res.Error
}

// createHostEvent is the host-side twin of createEvent; hosts have no app row.
func createHostEvent(tx *gorm.DB, hostID uint, kind, severity, title, message string, now time.Time) error {
	ev := &Event{
		HostID:    &hostID,
		Kind:      kind,
		Severity:  severity,
		Title:     title,
		Message:   message,
		CreatedAt: now,
	}
	return tx.Create(ev).Error
}

func hostLabel(h *Host) string {
	if h.Name != "" {
		return h.Name
	}
	return h.Hostname
}

func marshalJSON(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(buf)
}
