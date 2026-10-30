package storage

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

type ProbeStore struct{ db *gorm.DB }

func NewProbeStore(db *gorm.DB) *ProbeStore { return &ProbeStore{db: db} }

func (s *ProbeStore) Create(p *Probe) error {
	if p.Kind != ProbeHTTP && p.Kind != ProbeTCP {
		return ErrInvalid
	}
	if p.Name == "" || p.Target == "" {
		return ErrInvalid
	}
	if p.IntervalSec <= 0 {
		p.IntervalSec = 60
	}
	if p.TimeoutMs <= 0 {
		p.TimeoutMs = 5000
	}
	if p.FailureThreshold <= 0 {
		p.FailureThreshold = 3
	}
	if p.Status == "" {
		p.Status = StatusUnknown
	}
	if p.Method == "" {
		p.Method = "GET"
	}
	if p.NextCheckAt.IsZero() {
		p.NextCheckAt = time.Now().UTC().Add(time.Duration(p.IntervalSec) * time.Second)
	}
	return s.db.Create(p).Error
}

func (s *ProbeStore) Get(id uint) (*Probe, error) {
	var p Probe
	if err := s.db.First(&p, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (s *ProbeStore) ListPage(appID *uint, page, per int) ([]Probe, int64, error) {
	page, per = NormalizePage(page, per)
	q := s.db.Model(&Probe{})
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []Probe
	if err := q.Order("id ASC").Offset((page - 1) * per).Limit(per).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *ProbeStore) ListAll(appID *uint) ([]Probe, error) {
	q := s.db.Model(&Probe{})
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	var items []Probe
	err := q.Order("id ASC").Find(&items).Error
	return items, err
}

func (s *ProbeStore) Update(id uint, updates map[string]any) (*Probe, error) {
	if len(updates) > 0 {
		if err := s.db.Model(&Probe{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return nil, err
		}
	}
	return s.Get(id)
}

// Delete removes a probe and its results in one transaction.
func (s *ProbeStore) Delete(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("probe_id = ?", id).Delete(&ProbeResult{}).Error; err != nil {
			return err
		}
		res := tx.Delete(&Probe{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// Due returns enabled probes whose next check is at or before now.
func (s *ProbeStore) Due(now time.Time, limit int) ([]Probe, error) {
	var items []Probe
	err := s.db.Where("enabled = ? AND next_check_at <= ?", true, now).
		Order("next_check_at ASC").Limit(limit).Find(&items).Error
	return items, err
}

// AdvanceNextCheck moves the schedule only if nobody else already moved it.
func (s *ProbeStore) AdvanceNextCheck(id uint, prev, next time.Time) (bool, error) {
	res := s.db.Model(&Probe{}).
		Where("id = ? AND next_check_at = ?", id, prev).
		Update("next_check_at", next)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// RecordResult persists one observation and updates the probe state in the
// same transaction. It returns the updated probe and the event kind when the
// state changed ("" otherwise). The state update is compare-and-swap so a
// racing manual check cannot emit duplicate up/down events.
func (s *ProbeStore) RecordResult(probeID uint, ok bool, statusCode, latencyMs int, errMsg string, now time.Time) (*Probe, string, error) {
	var out Probe
	transition := ""
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var p Probe
		if err := tx.First(&p, probeID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		res := ProbeResult{
			ProbeID:    p.ID,
			OK:         ok,
			StatusCode: statusCode,
			LatencyMs:  latencyMs,
			Error:      errMsg,
			CheckedAt:  now,
		}
		if err := tx.Create(&res).Error; err != nil {
			return err
		}

		nextStatus := p.Status
		nextFailures := 0
		if ok {
			nextStatus = StatusUp
			if p.Status == StatusDown {
				transition = EventProbeUp
			}
		} else {
			nextFailures = p.ConsecutiveFailures + 1
			if nextFailures >= p.FailureThreshold {
				if p.Status != StatusDown {
					transition = EventProbeDown
				}
				nextStatus = StatusDown
			}
		}

		updates := map[string]any{
			"status":               nextStatus,
			"consecutive_failures": nextFailures,
			"last_checked_at":      now,
			"last_error":           errMsg,
			"last_latency_ms":      latencyMs,
		}
		if ok {
			updates["last_ok_at"] = now
		}
		r := tx.Model(&Probe{}).
			Where("id = ? AND status = ? AND consecutive_failures = ?", p.ID, p.Status, p.ConsecutiveFailures).
			Updates(updates)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return ErrConflict
		}

		if transition != "" {
			ev := &Event{
				AppID:     p.AppID,
				ProbeID:   &p.ID,
				Kind:      transition,
				Severity:  SeverityInfo,
				Title:     "探针恢复: " + p.Name,
				Message:   "目标 " + p.Target + " 已恢复",
				CreatedAt: now,
			}
			if transition == EventProbeDown {
				ev.Severity = SeverityCritical
				ev.Title = "探针异常: " + p.Name
				ev.Message = "目标 " + p.Target + " 连续失败 " + itoa(nextFailures) + " 次: " + errMsg
			}
			if err := tx.Create(ev).Error; err != nil {
				return err
			}
		}

		p.Status = nextStatus
		p.ConsecutiveFailures = nextFailures
		p.LastCheckedAt = &now
		p.LastError = errMsg
		p.LastLatencyMs = latencyMs
		if ok {
			p.LastOKAt = &now
		}
		out = p
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return &out, transition, nil
}

func (s *ProbeStore) Results(probeID uint, since *time.Time, page, per int) ([]ProbeResult, int64, error) {
	page, per = NormalizePage(page, per)
	q := s.db.Model(&ProbeResult{}).Where("probe_id = ?", probeID)
	if since != nil {
		q = q.Where("checked_at >= ?", *since)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []ProbeResult
	if err := q.Order("checked_at DESC, id DESC").Offset((page - 1) * per).Limit(per).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *ProbeStore) PruneResults(cutoff time.Time) (int64, error) {
	res := s.db.Where("checked_at < ?", cutoff).Delete(&ProbeResult{})
	return res.RowsAffected, res.Error
}

func (s *ProbeStore) CountByStatus() (map[string]int64, error) {
	type row struct {
		Status string
		N      int64
	}
	var rows []row
	if err := s.db.Model(&Probe{}).Select("status, COUNT(*) AS n").Group("status").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]int64{StatusUnknown: 0, StatusUp: 0, StatusDown: 0}
	for _, r := range rows {
		out[r.Status] = r.N
	}
	return out, nil
}

func (s *ProbeStore) Count() (int64, error) {
	var n int64
	err := s.db.Model(&Probe{}).Count(&n).Error
	return n, err
}

// itoa avoids pulling strconv into this file's hot path signature.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// UpdateForApp applies a patch to every probe of one app (used when an app is
// archived, so its probes stop firing).
func (s *ProbeStore) UpdateForApp(appID uint, updates map[string]any) error {
	if len(updates) == 0 {
		return nil
	}
	return s.db.Model(&Probe{}).Where("app_id = ?", appID).Updates(updates).Error
}
