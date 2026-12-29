package storage

import (
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const bcryptCost = 12

// AdminStore manages the single-role operator accounts.
type AdminStore struct{ db *gorm.DB }

func NewAdminStore(db *gorm.DB) *AdminStore { return &AdminStore{db: db} }

// Count returns the number of admin accounts (used for first-run bootstrap).
func (s *AdminStore) Count() (int64, error) {
	var n int64
	err := s.db.Model(&AdminUser{}).Count(&n).Error
	return n, err
}

// Create hashes the password and inserts a new admin account.
func (s *AdminStore) Create(username, password, displayName string) (*AdminUser, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(password) < 8 {
		return nil, ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return nil, err
	}
	u := &AdminUser{
		Username:     username,
		PasswordHash: string(hash),
		DisplayName:  displayName,
		IsActive:     true,
	}
	if err := s.db.Create(u).Error; err != nil {
		return nil, ErrDuplicate
	}
	return u, nil
}

// Authenticate verifies a username/password pair.
func (s *AdminStore) Authenticate(username, password string) (*AdminUser, error) {
	var u AdminUser
	err := s.db.Where("username = ?", strings.TrimSpace(username)).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !u.IsActive {
		return nil, ErrInvalid
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return nil, ErrInvalid
	}
	now := time.Now().UTC()
	s.db.Model(&AdminUser{}).Where("id = ?", u.ID).Update("last_login_at", now)
	u.LastLoginAt = &now
	return &u, nil
}

// FirstActive returns the first active admin account. The desktop app uses it
// to issue an automatic session without a login form.
func (s *AdminStore) FirstActive() (*AdminUser, error) {
	var u AdminUser
	err := s.db.Where("is_active = ?", true).Order("id").First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *AdminStore) GetByID(id uint) (*AdminUser, error) {
	var u AdminUser
	if err := s.db.First(&u, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

// VerifyPassword checks the current password without changing it.
func (s *AdminStore) VerifyPassword(id uint, password string) error {
	u, err := s.GetByID(id)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return ErrInvalid
	}
	return nil
}

func (s *AdminStore) SetPassword(id uint, password string) error {
	if len(password) < 8 {
		return ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return err
	}
	return s.db.Model(&AdminUser{}).Where("id = ?", id).Update("password_hash", string(hash)).Error
}

func (s *AdminStore) UpdateProfile(id uint, displayName string) error {
	return s.db.Model(&AdminUser{}).Where("id = ?", id).Update("display_name", displayName).Error
}

// ResetAll replaces every admin account with a single new one. It backs the
// explicit `-reset-admin` CLI flag; normal startup never calls it.
func (s *AdminStore) ResetAll(username, password, displayName string) (*AdminUser, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(password) < 8 {
		return nil, ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return nil, err
	}
	u := &AdminUser{
		Username:     username,
		PasswordHash: string(hash),
		DisplayName:  displayName,
		IsActive:     true,
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM admin_users").Error; err != nil {
			return err
		}
		return tx.Create(u).Error
	})
	if err != nil {
		return nil, err
	}
	return u, nil
}
