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

// AgentKeyPrefix is the visible prefix of every issued agent key. It is
// distinct from the app APIKey prefix so the two credential types can never be
// confused at a glance or by the server.
const AgentKeyPrefix = "agk_"

type AgentKeyStore struct{ db *gorm.DB }

func NewAgentKeyStore(db *gorm.DB) *AgentKeyStore { return &AgentKeyStore{db: db} }

// Create issues a new agent key and returns the plaintext exactly once.
func (s *AgentKeyStore) Create(hostID uint) (string, *AgentKey, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	plain := AgentKeyPrefix + hex.EncodeToString(buf)
	k := &AgentKey{
		HostID:  hostID,
		KeyHash: hashAgentKey(plain),
		Prefix:  plain[:12],
	}
	if err := s.db.Create(k).Error; err != nil {
		return "", nil, err
	}
	return plain, k, nil
}

func (s *AgentKeyStore) List(hostID uint) ([]AgentKey, error) {
	var keys []AgentKey
	err := s.db.Where("host_id = ?", hostID).Order("id DESC").Find(&keys).Error
	return keys, err
}

// Revoke marks a key unusable. The row is kept for audit purposes.
func (s *AgentKeyStore) Revoke(hostID, keyID uint) error {
	res := s.db.Model(&AgentKey{}).
		Where("id = ? AND host_id = ? AND revoked_at IS NULL", keyID, hostID).
		Update("revoked_at", time.Now().UTC())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// Authenticate resolves a presented key to its host. Disabled hosts and
// revoked keys are rejected.
func (s *AgentKeyStore) Authenticate(raw string) (*Host, *AgentKey, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, AgentKeyPrefix) {
		return nil, nil, ErrNotFound
	}
	var k AgentKey
	err := s.db.Where("key_hash = ? AND revoked_at IS NULL", hashAgentKey(raw)).First(&k).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	var h Host
	if err := s.db.First(&h, k.HostID).Error; err != nil {
		return nil, nil, ErrNotFound
	}
	if !h.Enabled {
		return nil, nil, ErrInvalid
	}
	now := time.Now().UTC()
	if k.LastUsedAt == nil || now.Sub(*k.LastUsedAt) > time.Minute {
		s.db.Model(&AgentKey{}).Where("id = ?", k.ID).Update("last_used_at", now)
		k.LastUsedAt = &now
	}
	return &h, &k, nil
}

func hashAgentKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}
