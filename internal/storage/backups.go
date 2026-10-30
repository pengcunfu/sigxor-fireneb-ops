package storage

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// BackupFilter selects backups for list pages.
type BackupFilter struct {
	AppID *uint
	Kind  string
	Q     string
	From  *time.Time
	To    *time.Time
	Page  int
	Per   int
}

type BackupStore struct{ db *gorm.DB }

func NewBackupStore(db *gorm.DB) *BackupStore { return &BackupStore{db: db} }

func (s *BackupStore) Create(b *Backup) error {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	return s.db.Create(b).Error
}

// CreateFromPending inserts the backup row and deletes the upload session in
// one transaction. This keeps a completed upload from being mistaken for an
// abandoned one by the sweeper.
func (s *BackupStore) CreateFromPending(b *Backup, pendingID uint) error {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(b).Error; err != nil {
			return err
		}
		return tx.Delete(&PendingUpload{}, pendingID).Error
	})
}

func (s *BackupStore) Get(id uint) (*Backup, error) {
	var b Backup
	if err := s.db.First(&b, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &b, nil
}

// GetForApp scopes the lookup to one app so API keys cannot read other apps.
func (s *BackupStore) GetForApp(appID, id uint) (*Backup, error) {
	var b Backup
	err := s.db.Where("id = ? AND app_id = ?", id, appID).First(&b).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *BackupStore) ListPage(f BackupFilter) ([]Backup, int64, error) {
	f.Page, f.Per = NormalizePage(f.Page, f.Per)
	q := s.db.Model(&Backup{})
	if f.AppID != nil {
		q = q.Where("app_id = ?", *f.AppID)
	}
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.Q != "" {
		like := "%" + f.Q + "%"
		q = q.Where("filename LIKE ? OR note LIKE ? OR source LIKE ?", like, like, like)
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("created_at <= ?", *f.To)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []Backup
	if err := q.Order("created_at DESC, id DESC").Offset((f.Page - 1) * f.Per).Limit(f.Per).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// Delete removes the metadata row and returns it (the caller removes the file).
func (s *BackupStore) Delete(id uint) (*Backup, error) {
	var b Backup
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&b, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		return tx.Delete(&Backup{}, id).Error
	})
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// DeleteByIDs removes rows in one transaction and returns them so the caller
// can delete the payload files afterwards.
func (s *BackupStore) DeleteByIDs(ids []uint) ([]Backup, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []Backup
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id IN ?", ids).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Where("id IN ?", ids).Delete(&Backup{}).Error
	})
	return rows, err
}

func (s *BackupStore) LatestForApp(appID uint) (*Backup, error) {
	var b Backup
	err := s.db.Where("app_id = ?", appID).Order("created_at DESC, id DESC").First(&b).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// RetentionCandidates returns rows that fall outside either retention rule.
func (s *BackupStore) RetentionCandidates(appID uint, maxCount, maxAgeDays int, now time.Time) ([]Backup, error) {
	if maxCount <= 0 && maxAgeDays <= 0 {
		return nil, nil
	}
	var rows []Backup
	if err := s.db.Where("app_id = ?", appID).Order("created_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	var cutoff time.Time
	if maxAgeDays > 0 {
		cutoff = now.AddDate(0, 0, -maxAgeDays)
	}
	var out []Backup
	for i, b := range rows {
		tooMany := maxCount > 0 && i >= maxCount
		tooOld := maxAgeDays > 0 && b.CreatedAt.Before(cutoff)
		if tooMany || tooOld {
			out = append(out, b)
		}
	}
	return out, nil
}

func (s *BackupStore) TotalSize() (int64, error) {
	var n int64
	err := s.db.Model(&Backup{}).Select("COALESCE(SUM(size),0)").Scan(&n).Error
	return n, err
}

func (s *BackupStore) Count() (int64, error) {
	var n int64
	err := s.db.Model(&Backup{}).Count(&n).Error
	return n, err
}

// StatsSince returns the count and total size of backups created at/after t.
func (s *BackupStore) StatsSince(t time.Time) (int64, int64, error) {
	type row struct {
		N    int64
		Size int64
	}
	var r row
	err := s.db.Model(&Backup{}).Select("COUNT(*) AS n, COALESCE(SUM(size),0) AS size").
		Where("created_at >= ?", t).Scan(&r).Error
	return r.N, r.Size, err
}

// CountForApp returns how many backups an app currently has.
func (s *BackupStore) CountForApp(appID uint) (int64, error) {
	var n int64
	err := s.db.Model(&Backup{}).Where("app_id = ?", appID).Count(&n).Error
	return n, err
}
