package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// APIKeyPrefix is the visible prefix of every issued key.
const APIKeyPrefix = "sxo_"

type APIKeyStore struct{ db *gorm.DB }

func NewAPIKeyStore(db *gorm.DB) *APIKeyStore { return &APIKeyStore{db: db} }

// Create issues a new key and returns the plaintext exactly once.
func (s *APIKeyStore) Create(appID uint, name string) (string, *APIKey, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	plain := APIKeyPrefix + hex.EncodeToString(buf)
	prefix := plain[:12]
	k := &APIKey{
		AppID:   appID,
		Name:    strings.TrimSpace(name),
		KeyHash: hashKey(plain),
		Prefix:  prefix,
	}
	if err := s.db.Create(k).Error; err != nil {
		return "", nil, err
	}
	return plain, k, nil
}

func (s *APIKeyStore) List(appID uint) ([]APIKey, error) {
	var keys []APIKey
	err := s.db.Where("app_id = ?", appID).Order("id DESC").Find(&keys).Error
	return keys, err
}

// Revoke marks a key unusable. The row is kept for audit purposes.
func (s *APIKeyStore) Revoke(appID, keyID uint) error {
	res := s.db.Model(&APIKey{}).
		Where("id = ? AND app_id = ? AND revoked_at IS NULL", keyID, appID).
		Update("revoked_at", time.Now().UTC())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// Authenticate resolves a presented key to its app. Disabled apps and revoked
// keys are rejected.
func (s *APIKeyStore) Authenticate(raw string) (*App, *APIKey, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, APIKeyPrefix) {
		return nil, nil, ErrNotFound
	}
	var k APIKey
	err := s.db.Where("key_hash = ? AND revoked_at IS NULL", hashKey(raw)).First(&k).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	var app App
	if err := s.db.First(&app, k.AppID).Error; err != nil {
		return nil, nil, ErrNotFound
	}
	if !app.Enabled {
		return nil, nil, ErrInvalid
	}
	now := time.Now().UTC()
	if k.LastUsedAt == nil || now.Sub(*k.LastUsedAt) > time.Minute {
		s.db.Model(&APIKey{}).Where("id = ?", k.ID).Update("last_used_at", now)
		k.LastUsedAt = &now
	}
	return &app, &k, nil
}

func hashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}
