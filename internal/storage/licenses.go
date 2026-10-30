package storage

import (
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// LicenseFilter selects the license list.
type LicenseFilter struct {
	Query  string
	Status string // active | inactive | expiring | expired
	Page   int
	Per    int
}

// ExpiringSoonDays defines the "expiring soon" window used by list and stats.
const ExpiringSoonDays = 30

type LicenseStore struct{ db *gorm.DB }

func NewLicenseStore(db *gorm.DB) *LicenseStore { return &LicenseStore{db: db} }

// GenerateLicenseKey derives the license key from the machine code (bcrypt
// prefix), matching the legacy fireneb-auth scheme: clients can re-derive and
// check it, and the value is stable per machine.
func GenerateLicenseKey(machineCode string) (string, error) {
	sum, err := bcrypt.GenerateFromPassword([]byte(machineCode), bcrypt.MinCost)
	if err != nil {
		return "", err
	}
	key := sum
	const keyLen = 32
	if len(key) < keyLen {
		return "", errors.New("license key too short")
	}
	// bcrypt's alphabet is ./A-Za-z0-9, safe as a license string.
	return string(key[:keyLen]), nil
}

// Create issues a license for a machine code.
func (s *LicenseStore) Create(machineCode, name string, validUntil time.Time, appID *uint) (*License, error) {
	key, err := GenerateLicenseKey(machineCode)
	if err != nil {
		return nil, err
	}
	l := &License{
		MachineCode: machineCode,
		LicenseKey:  key,
		Name:        name,
		ValidUntil:  validUntil,
		IsActive:    true,
		AppID:       appID,
	}
	if err := s.db.Create(l).Error; err != nil {
		return nil, err
	}
	return l, nil
}

func (s *LicenseStore) Get(id uint) (*License, error) {
	var l License
	if err := s.db.First(&l, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &l, nil
}

// GetByMachine resolves a machine code; ErrNotFound when absent.
func (s *LicenseStore) GetByMachine(machineCode string) (*License, error) {
	var l License
	err := s.db.Where("machine_code = ?", machineCode).First(&l).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

func (s *LicenseStore) ListPage(f LicenseFilter) ([]License, int64, error) {
	f.Page, f.Per = NormalizePage(f.Page, f.Per)
	q := s.db.Model(&License{})
	now := time.Now().UTC()
	if f.Query != "" {
		like := "%" + f.Query + "%"
		q = q.Where("machine_code LIKE ? OR name LIKE ?", like, like)
	}
	switch f.Status {
	case "active":
		q = q.Where("is_active = ? AND valid_until >= ?", true, now)
	case "inactive":
		q = q.Where("is_active = ?", false)
	case "expired":
		q = q.Where("valid_until < ?", now)
	case "expiring":
		q = q.Where("is_active = ? AND valid_until >= ? AND valid_until < ?",
			true, now, now.AddDate(0, 0, ExpiringSoonDays))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []License
	if err := q.Order("id DESC").Offset((f.Page - 1) * f.Per).Limit(f.Per).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// SetActive toggles a license; returns ErrNotFound when the row is missing.
func (s *LicenseStore) SetActive(id uint, active bool) error {
	res := s.db.Model(&License{}).Where("id = ?", id).Update("is_active", active)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// Extend moves valid_until out by days from today (cumulative), matching the
// legacy modify semantics.
func (s *LicenseStore) Extend(id uint, days int) (*License, error) {
	var l License
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&l, id).Error; err != nil {
			return err
		}
		base := l.ValidUntil
		if today := time.Now().UTC(); today.After(base) {
			base = today
		}
		l.ValidUntil = base.AddDate(0, 0, days)
		return tx.Model(&License{}).Where("id = ?", id).Update("valid_until", l.ValidUntil).Error
	})
	if err != nil {
		return nil, err
	}
	return &l, nil
}

func (s *LicenseStore) SetValidUntil(id uint, t time.Time) error {
	res := s.db.Model(&License{}).Where("id = ?", id).Update("valid_until", t)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *LicenseStore) Delete(id uint) error {
	res := s.db.Delete(&License{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchVerified updates last_verified_at (throttled by the caller).
func (s *LicenseStore) TouchVerified(id uint) {
	s.db.Model(&License{}).Where("id = ?", id).Update("last_verified_at", time.Now().UTC())
}

func (s *LicenseStore) Stats() (map[string]int64, error) {
	now := time.Now().UTC()
	type row struct {
		N int64
	}
	var total, active, inactive, expired, expiring row
	if err := s.db.Model(&License{}).Select("COUNT(*) AS n").Scan(&total).Error; err != nil {
		return nil, err
	}
	if err := s.db.Model(&License{}).Where("is_active = ? AND valid_until >= ?", true, now).
		Select("COUNT(*) AS n").Scan(&active).Error; err != nil {
		return nil, err
	}
	if err := s.db.Model(&License{}).Where("is_active = ?", false).Select("COUNT(*) AS n").Scan(&inactive).Error; err != nil {
		return nil, err
	}
	if err := s.db.Model(&License{}).Where("valid_until < ?", now).Select("COUNT(*) AS n").Scan(&expired).Error; err != nil {
		return nil, err
	}
	if err := s.db.Model(&License{}).
		Where("is_active = ? AND valid_until >= ? AND valid_until < ?", true, now, now.AddDate(0, 0, ExpiringSoonDays)).
		Select("COUNT(*) AS n").Scan(&expiring).Error; err != nil {
		return nil, err
	}
	return map[string]int64{
		"total": total.N, "active": active.N, "inactive": inactive.N,
		"expired": expired.N, "expiring": expiring.N,
	}, nil
}

// --- audit log ---

func (s *LicenseStore) AddAudit(username, action, machineCode, detail string) error {
	return s.db.Create(&LicenseAudit{
		Username:    username,
		Action:      action,
		MachineCode: machineCode,
		Detail:      detail,
		CreatedAt:   time.Now().UTC(),
	}).Error
}

func (s *LicenseStore) ListAudits(limit int) ([]LicenseAudit, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	var items []LicenseAudit
	err := s.db.Order("id DESC").Limit(limit).Find(&items).Error
	return items, err
}
