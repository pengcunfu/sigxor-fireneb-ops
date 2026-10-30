// Package blob is the payload storage abstraction. SQLite keeps only metadata;
// backup bytes live in the configured backend (local filesystem for
// development, Tencent COS for production).
package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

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
}

var (
	ErrTooLarge     = errors.New("payload exceeds size limit")
	ErrInvalidPath  = errors.New("invalid storage path")
	ErrNotSupported = errors.New("operation not supported by backend")
)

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
