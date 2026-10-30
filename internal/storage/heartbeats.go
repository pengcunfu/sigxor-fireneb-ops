package storage

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// HeartbeatReport is the client-supplied part of a heartbeat.
type HeartbeatReport struct {
	Instance      string
	Name          string
	Hostname      string
	Version       string
	Status        string
	Message       string
	Metadata      string
	StaleAfterSec int
}

type HeartbeatStore struct{ db *gorm.DB }

func NewHeartbeatStore(db *gorm.DB) *HeartbeatStore { return &HeartbeatStore{db: db} }

// Report upserts an instance and returns the row plus the state transition
// ("heartbeat_recovered" / "instance_error" / ""). Server time is authoritative.
func (s *HeartbeatStore) Report(appID uint, in HeartbeatReport, now time.Time) (*Heartbeat, string, error) {
	if in.Instance == "" {
		in.Instance = "default"
	}
	if in.Status == "" {
		in.Status = HeartbeatOK
	}
	if in.Status != HeartbeatOK && in.Status != HeartbeatError {
		return nil, "", ErrInvalid
	}

	var out Heartbeat
	transition := ""
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var h Heartbeat
		err := tx.Where("app_id = ? AND instance = ?", appID, in.Instance).First(&h).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			h = Heartbeat{
				AppID:         appID,
				Instance:      in.Instance,
				Name:          in.Name,
				Hostname:      in.Hostname,
				Version:       in.Version,
				Status:        in.Status,
				Message:       in.Message,
				Metadata:      in.Metadata,
				StaleAfterSec: in.StaleAfterSec,
				LastSeen:      now,
				FirstSeenAt:   now,
			}
			if err := tx.Create(&h).Error; err != nil {
				return err
			}
			if in.Status == HeartbeatError {
				transition = EventInstanceError
				if err := createEvent(tx, appID, nil, EventInstanceError, SeverityWarning,
					"实例异常: "+in.Instance, in.Message, now); err != nil {
					return err
				}
			}
			out = h
			return nil
		}
		if err != nil {
			return err
		}

		prevStatus := h.Status
		switch {
		case in.Status == HeartbeatOK && (prevStatus == HeartbeatStale || prevStatus == HeartbeatError):
			transition = EventHeartbeatRecover
			if err := createEvent(tx, appID, nil, EventHeartbeatRecover, SeverityInfo,
				"实例恢复: "+in.Instance, "心跳已恢复", now); err != nil {
				return err
			}
		case in.Status == HeartbeatError && prevStatus != HeartbeatError:
			transition = EventInstanceError
			if err := createEvent(tx, appID, nil, EventInstanceError, SeverityWarning,
				"实例异常: "+in.Instance, in.Message, now); err != nil {
				return err
			}
		}

		updates := map[string]any{
			"name":            in.Name,
			"hostname":        in.Hostname,
			"version":         in.Version,
			"status":          in.Status,
			"message":         in.Message,
			"metadata":        in.Metadata,
			"stale_after_sec": in.StaleAfterSec,
			"last_seen":       now,
		}
		if err := tx.Model(&Heartbeat{}).Where("id = ?", h.ID).Updates(updates).Error; err != nil {
			return err
		}
		h.Name, h.Hostname, h.Version = in.Name, in.Hostname, in.Version
		h.Status, h.Message, h.Metadata, h.LastSeen = in.Status, in.Message, in.Metadata, now
		h.StaleAfterSec = in.StaleAfterSec
		out = h
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return &out, transition, nil
}

func (s *HeartbeatStore) List(appID uint) ([]Heartbeat, error) {
	var items []Heartbeat
	err := s.db.Where("app_id = ?", appID).Order("last_seen DESC").Find(&items).Error
	return items, err
}

// ListStale returns healthy instances of one app that have not reported within
// their effective timeout. Instances may override the app-level timeout.
func (s *HeartbeatStore) ListStale(appID uint, now time.Time, timeout time.Duration) ([]Heartbeat, error) {
	var rows []Heartbeat
	if err := s.db.Where("app_id = ? AND status = ?", appID, HeartbeatOK).Find(&rows).Error; err != nil {
		return nil, err
	}
	var items []Heartbeat
	for _, h := range rows {
		effective := timeout
		if h.StaleAfterSec >= 30 {
			effective = time.Duration(h.StaleAfterSec) * time.Second
		}
		if h.LastSeen.Before(now.Add(-effective)) {
			items = append(items, h)
		}
	}
	return items, nil
}

// MarkStale flips one instance to stale and records an event. The CAS update
// prevents a heartbeat that lands mid-scan from being clobbered.
func (s *HeartbeatStore) MarkStale(id uint, appID uint, instance string, now time.Time) (bool, error) {
	changed := false
	err := s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Heartbeat{}).
			Where("id = ? AND status = ?", id, HeartbeatOK).
			Update("status", HeartbeatStale)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		changed = true
		return createEvent(tx, appID, nil, EventHeartbeatStale, SeverityCritical,
			"心跳超时: "+instance, "实例超过设定时间未上报心跳", now)
	})
	return changed, err
}

func (s *HeartbeatStore) CountByStatus() (map[string]int64, error) {
	type row struct {
		Status string
		N      int64
	}
	var rows []row
	if err := s.db.Model(&Heartbeat{}).Select("status, COUNT(*) AS n").Group("status").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]int64{HeartbeatOK: 0, HeartbeatError: 0, HeartbeatStale: 0}
	for _, r := range rows {
		out[r.Status] = r.N
	}
	return out, nil
}

func (s *HeartbeatStore) Count() (int64, error) {
	var n int64
	err := s.db.Model(&Heartbeat{}).Count(&n).Error
	return n, err
}
