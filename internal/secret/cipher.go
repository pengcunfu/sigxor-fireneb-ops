// Package secret seals small credentials (SSH passwords and private keys) at
// rest with AES-256-GCM, using a key derived from the deployment JWT secret.
//
// Both the web API and the desktop tunnel manager need to open the same
// stored credentials, so the cipher lives in its own package instead of
// being private to webapi.
package secret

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

// Prefix marks the sealed values written by Cipher. It lets a future
// key-rotation scheme recognise old ciphertexts.
const Prefix = "v1:"

// Cipher seals SSH passwords and private keys at rest. The key is derived
// from the deployment's JWT secret, so rotating that secret intentionally
// makes stored credentials unreadable (they must be re-entered).
type Cipher struct {
	aead cipher.AEAD
}

// New derives the credential key from jwtSecret. Domain separation keeps the
// derived key from ever matching the JWT signing key itself.
func New(jwtSecret string) *Cipher {
	sum := sha256.Sum256([]byte("databak/ssh-credentials/v1\x00" + jwtSecret))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		panic("secret: aes: " + err.Error())
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic("secret: gcm: " + err.Error())
	}
	return &Cipher{aead: aead}
}

// Seal encrypts plain and returns a "v1:"-prefixed, base64-wrapped payload.
// Empty input stays empty so "not configured" is representable.
func (c *Cipher) Seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := c.aead.Seal(nonce, nonce, []byte(plain), nil)
	return Prefix + base64.StdEncoding.EncodeToString(out), nil
}

// Open reverses Seal.
func (c *Cipher) Open(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	if !strings.HasPrefix(sealed, Prefix) {
		return "", errors.New("secret: unsupported SSH credential format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, Prefix))
	if err != nil {
		return "", err
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("secret: truncated SSH credential")
	}
	plain, err := c.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
