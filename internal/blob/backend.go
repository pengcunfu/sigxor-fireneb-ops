// Package blob is the payload storage abstraction. SQLite keeps only metadata;
// backup bytes live in the configured backend (local filesystem for
// development, Tencent COS for production).
package blob

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
)

// UploadTTL is how long a direct-upload URL stays usable. Backup dumps can be
// several gigabytes and production links are often slow, so this is generous;
// the pending-upload sweeper removes objects that are never completed.
const UploadTTL = 24 * time.Hour

// Info describes a stored payload.
type Info struct {
	RelPath string // backend key (local: relative path; COS: object key)
	Size    int64
	SHA256  string
}

// BackendInfo is safe to expose in the admin UI: no credentials.
type BackendInfo struct {
	Kind              string `json:"kind"`
	Location          string `json:"location"`
	Prefix            string `json:"prefix,omitempty"`
	Presigned         bool   `json:"presigned"`
	PresignTTLSeconds int    `json:"presignTtlSeconds,omitempty"`
	DirectUpload      bool   `json:"directUpload"`
}

// PresignedUpload describes a client-side upload: the client sends the bytes
// straight to the storage provider, so payload traffic never touches sigxoroperations.
type PresignedUpload struct {
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expiresAt"`
}

// ObjectInfo is a metadata-only lookup (no payload transfer).
type ObjectInfo struct {
	Size int64
	ETag string
}

var (
	ErrTooLarge       = errors.New("payload exceeds size limit")
	ErrInvalidPath    = errors.New("invalid storage path")
	ErrNotSupported   = errors.New("operation not supported by backend")
	ErrObjectNotFound = errors.New("object not found")
)

// DirectBackend is implemented by backends that can hand the client a signed
// upload URL. sigxoroperations generates the object key, the client writes the bytes,
// and sigxoroperations only records metadata after a HEAD confirms the object exists.
type DirectBackend interface {
	NewKey(appID uint) (string, error)
	PresignPut(ctx context.Context, key string, ttl time.Duration) (PresignedUpload, error)
	Stat(ctx context.Context, key string) (ObjectInfo, error)
}

// Backend stores opaque payloads.
type Backend interface {
	// Save streams r into the backend and returns its key, size and SHA-256.
	Save(ctx context.Context, r io.Reader, appID uint, maxBytes int64) (Info, error)
	// Open is used by backends that serve bytes through the process (local).
	// COS returns ErrNotSupported and uses PresignGet instead.
	Open(ctx context.Context, key string) (io.ReadSeekCloser, time.Time, error)
	// PresignGet returns a short-lived direct-download URL. Local returns
	// ErrNotSupported.
	PresignGet(ctx context.Context, key, filename string, ttl time.Duration) (string, error)
	Remove(ctx context.Context, key string) error
	// SweepTemp cleans abandoned upload temp files.
	SweepTemp(maxAge time.Duration) (int, error)
	Info() BackendInfo
}

// Config selects and configures a backend.
type Config struct {
	Backend  string
	LocalDir string
	TempDir  string
	COS      COSConfig
}

// COSConfig contains Tencent Cloud COS settings.
type COSConfig struct {
	SecretID     string
	SecretKey    string
	Bucket       string
	Region       string
	Endpoint     string
	Prefix       string
	SSE          string // optional, e.g. AES256
	StorageClass string // optional, e.g. STANDARD_IA
	PresignTTL   time.Duration
}

// New builds the configured backend.
func New(cfg Config) (Backend, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Backend)) {
	case "", "local":
		return NewLocal(cfg.LocalDir)
	case "cos":
		return NewCOS(cfg.COS, cfg.TempDir)
	default:
		return nil, fmt.Errorf("unknown storage backend %q", cfg.Backend)
	}
}

// newObjectKey builds <prefix><appID>/<yyyy>/<mm>/<random>.bin. Keys are
// server-generated so clients cannot choose their own storage path.
func newObjectKey(prefix string, appID uint) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	now := time.Now().UTC()
	return path.Join(prefix,
		strconv.FormatUint(uint64(appID), 10),
		now.Format("2006"), now.Format("01"),
		hex.EncodeToString(buf)+".bin",
	), nil
}

func normalizePrefix(prefix string) string {
	prefix = strings.Trim(strings.TrimSpace(prefix), "/")
	if prefix == "" {
		return ""
	}
	return prefix + "/"
}

// ctxReader aborts a long copy when the request is cancelled.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
