package webapi

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

// secretPrefix marks the sealed values written by sshCipher. The prefix lets a
// future key-rotation scheme recognise old ciphertexts.
const secretPrefix = "v1:"

// sshCipher seals SSH passwords and private keys at rest with AES-256-GCM.
// The key is derived from the deployment's JWT secret, so rotating that secret
// intentionally makes stored credentials unreadable (they must be re-entered).
type sshCipher struct {
	aead cipher.AEAD
}

func newSSHCipher(jwtSecret string) *sshCipher {
	// Domain separation keeps the derived key from ever matching the JWT
	// signing key itself.
	sum := sha256.Sum256([]byte("databak/ssh-credentials/v1\x00" + jwtSecret))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		panic("webapi: aes: " + err.Error())
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic("webapi: gcm: " + err.Error())
	}
	return &sshCipher{aead: aead}
}

// Seal encrypts plain and returns a "v1:"-prefixed, base64-wrapped payload.
// Empty input stays empty so "not configured" is representable.
func (c *sshCipher) Seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := c.aead.Seal(nonce, nonce, []byte(plain), nil)
	return secretPrefix + base64.StdEncoding.EncodeToString(out), nil
}

// Open reverses Seal.
func (c *sshCipher) Open(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	if !strings.HasPrefix(sealed, secretPrefix) {
		return "", errors.New("webapi: unsupported SSH credential format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, secretPrefix))
	if err != nil {
		return "", err
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("webapi: truncated SSH credential")
	}
	plain, err := c.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
