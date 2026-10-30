package storage

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// EventFilter selects the event feed.
type EventFilter struct {
	AppID        *uint
	Kind         string
	Severity     string
	Acknowledged *bool
	Page         int
	Per          int
}

type EventStore struct{ db *gorm.DB }

func NewEventStore(db *gorm.DB) *EventStore { return &EventStore{db: db} }

func (s *EventStore) Create(e *Event) error {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	return s.db.Create(e).Error
}

func (s *EventStore) ListPage(f EventFilter) ([]Event, int64, error) {
	f.Page, f.Per = NormalizePage(f.Page, f.Per)
	q := s.db.Model(&Event{})
	if f.AppID != nil {
		q = q.Where("app_id = ?", *f.AppID)
	}
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.Severity != "" {
		q = q.Where("severity = ?", f.Severity)
	}
	if f.Acknowledged != nil {
		q = q.Where("acknowledged = ?", *f.Acknowledged)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []Event
	if err := q.Order("created_at DESC, id DESC").Offset((f.Page - 1) * f.Per).Limit(f.Per).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *EventStore) Get(id uint) (*Event, error) {
	var e Event
	if err := s.db.First(&e, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &e, nil
}

func (s *EventStore) Ack(id uint) error {
	res := s.db.Model(&Event{}).Where("id = ?", id).Update("acknowledged", true)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *EventStore) AckAll() (int64, error) {
	res := s.db.Model(&Event{}).Where("acknowledged = ?", false).Update("acknowledged", true)
	return res.RowsAffected, res.Error
}

// Unnotified returns events still waiting for the webhook (bounded retries).
func (s *EventStore) Unnotified(limit int) ([]Event, error) {
	var items []Event
	err := s.db.Where("notified_at IS NULL AND notify_attempts < ?", 5).
		Order("id ASC").Limit(limit).Find(&items).Error
	return items, err
}

func (s *EventStore) MarkNotified(id uint) error {
	now := time.Now().UTC()
	return s.db.Model(&Event{}).Where("id = ?", id).Update("notified_at", now).Error
}

func (s *EventStore) MarkNotifyAttempt(id uint) error {
	return s.db.Model(&Event{}).Where("id = ?", id).
		UpdateColumn("notify_attempts", gorm.Expr("notify_attempts + 1")).Error
}

func (s *EventStore) CountUnacked() (int64, error) {
	var n int64
	err := s.db.Model(&Event{}).Where("acknowledged = ?", false).Count(&n).Error
	return n, err
}

func (s *EventStore) Recent(limit int) ([]Event, error) {
	var items []Event
	err := s.db.Order("created_at DESC, id DESC").Limit(limit).Find(&items).Error
	return items, err
}

// ExistsSince reports whether a matching event was created at/after since,
// used to deduplicate recurring reminders such as backup_overdue.
func (s *EventStore) ExistsSince(kind string, appID *uint, since time.Time) (bool, error) {
	q := s.db.Model(&Event{}).Where("kind = ? AND created_at >= ?", kind, since)
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *EventStore) Prune(cutoff time.Time) (int64, error) {
	res := s.db.Where("created_at < ? AND acknowledged = ?", cutoff, true).Delete(&Event{})
	return res.RowsAffected, res.Error
}

// createEvent is the transaction-scoped helper used by probe/heartbeat stores.
func createEvent(tx *gorm.DB, appID uint, probeID *uint, kind, severity, title, message string, now time.Time) error {
	ev := &Event{
		AppID:     &appID,
		ProbeID:   probeID,
		Kind:      kind,
		Severity:  severity,
		Title:     title,
		Message:   message,
		CreatedAt: now,
	}
	return tx.Create(ev).Error
}
