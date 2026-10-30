package storage

import (
	"errors"
	"regexp"
	"strings"

	"gorm.io/gorm"
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)

// ValidSlug reports whether s is a safe, URL-friendly app identifier.
func ValidSlug(s string) bool { return slugRe.MatchString(s) }

// AppFilter selects apps for the admin list.
type AppFilter struct {
	Q       string
	Enabled *bool
	Page    int
	Per     int
}

type AppStore struct{ db *gorm.DB }

func NewAppStore(db *gorm.DB) *AppStore { return &AppStore{db: db} }

func (s *AppStore) Create(a *App) (*App, error) {
	a.Slug = strings.TrimSpace(strings.ToLower(a.Slug))
	a.Name = strings.TrimSpace(a.Name)
	if !ValidSlug(a.Slug) || a.Name == "" {
		return nil, ErrInvalid
	}
	var n int64
	if err := s.db.Model(&App{}).Where("slug = ?", a.Slug).Count(&n).Error; err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, ErrDuplicate
	}
	if a.HeartbeatTimeoutSec <= 0 {
		a.HeartbeatTimeoutSec = 180
	}
	if err := s.db.Create(a).Error; err != nil {
		return nil, err
	}
	return a, nil
}

func (s *AppStore) GetByID(id uint) (*App, error) {
	var a App
	if err := s.db.First(&a, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &a, nil
}

func (s *AppStore) GetBySlug(slug string) (*App, error) {
	var a App
	if err := s.db.Where("slug = ?", slug).First(&a).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &a, nil
}

func (s *AppStore) ListPage(f AppFilter) ([]App, int64, error) {
	f.Page, f.Per = NormalizePage(f.Page, f.Per)
	q := s.db.Model(&App{})
	if f.Q != "" {
		like := "%" + f.Q + "%"
		q = q.Where("name LIKE ? OR slug LIKE ? OR server LIKE ?", like, like, like)
	}
	if f.Enabled != nil {
		q = q.Where("enabled = ?", *f.Enabled)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var apps []App
	if err := q.Order("id ASC").Offset((f.Page - 1) * f.Per).Limit(f.Per).Find(&apps).Error; err != nil {
		return nil, 0, err
	}
	return apps, total, nil
}

func (s *AppStore) ListAll() ([]App, error) {
	var apps []App
	err := s.db.Order("id ASC").Find(&apps).Error
	return apps, err
}

// Update applies an allowlisted patch. Callers build the map themselves.
func (s *AppStore) Update(id uint, updates map[string]any) (*App, error) {
	if slug, ok := updates["slug"].(string); ok {
		slug = strings.ToLower(strings.TrimSpace(slug))
		if !ValidSlug(slug) {
			return nil, ErrInvalid
		}
		var n int64
		if err := s.db.Model(&App{}).Where("slug = ? AND id <> ?", slug, id).Count(&n).Error; err != nil {
			return nil, err
		}
		if n > 0 {
			return nil, ErrDuplicate
		}
		updates["slug"] = slug
	}
	if len(updates) > 0 {
		res := s.db.Model(&App{}).Where("id = ?", id).Updates(updates)
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected == 0 {
			// Updates reports 0 for a no-op; distinguish a missing row.
			if _, err := s.GetByID(id); err != nil {
				return nil, err
			}
		}
	}
	return s.GetByID(id)
}

func (s *AppStore) Count() (int64, error) {
	var n int64
	err := s.db.Model(&App{}).Count(&n).Error
	return n, err
}

func (s *AppStore) CountEnabled() (int64, error) {
	var n int64
	err := s.db.Model(&App{}).Where("enabled = ?", true).Count(&n).Error
	return n, err
}

// NormalizePage clamps pagination parameters.
func NormalizePage(page, per int) (int, int) {
	if page < 1 {
		page = 1
	}
	if per < 1 {
		per = 20
	}
	if per > 100 {
		per = 100
	}
	return page, per
}
