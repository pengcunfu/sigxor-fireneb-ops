package storage

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// PendingUploadStore manages direct-upload sessions.
type PendingUploadStore struct{ db *gorm.DB }

func NewPendingUploadStore(db *gorm.DB) *PendingUploadStore {
	return &PendingUploadStore{db: db}
}

func (s *PendingUploadStore) Create(p *PendingUpload) error {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	return s.db.Create(p).Error
}

func (s *PendingUploadStore) GetByKey(key string) (*PendingUpload, error) {
	var p PendingUpload
	if err := s.db.Where("object_key = ?", key).First(&p).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (s *PendingUploadStore) Delete(id uint) error {
	return s.db.Delete(&PendingUpload{}, id).Error
}

func (s *PendingUploadStore) Count() (int64, error) {
	var n int64
	err := s.db.Model(&PendingUpload{}).Count(&n).Error
	return n, err
}

// DeleteExpired removes sessions older than cutoff and returns them so the
// caller can delete the corresponding objects.
func (s *PendingUploadStore) DeleteExpired(cutoff time.Time) ([]PendingUpload, error) {
	var rows []PendingUpload
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("created_at < ?", cutoff).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		ids := make([]uint, 0, len(rows))
		for _, p := range rows {
			ids = append(ids, p.ID)
		}
		return tx.Where("id IN ?", ids).Delete(&PendingUpload{}).Error
	})
	return rows, err
}
