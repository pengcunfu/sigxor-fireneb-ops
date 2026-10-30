package blob

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Local stores payloads under a directory. It is the development default.
type Local struct {
	root string
	tmp  string
}

// NewLocal ensures the root and temp directories exist.
func NewLocal(root string) (*Local, error) {
	tmp := filepath.Join(root, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	return &Local{root: root, tmp: tmp}, nil
}

func (l *Local) Root() string { return l.root }

func (l *Local) Info() BackendInfo {
	return BackendInfo{Kind: "local", Location: l.root}
}

// Save streams r into a temp file, hashing as it goes, then moves it into
// <root>/<appID>/<yyyy>/<mm>/<random>.bin.
func (l *Local) Save(ctx context.Context, r io.Reader, appID uint, maxBytes int64) (Info, error) {
	if maxBytes <= 0 {
		return Info{}, fmt.Errorf("blob: maxBytes must be positive")
	}
	f, err := os.CreateTemp(l.tmp, "up-*.part")
	if err != nil {
		return Info{}, fmt.Errorf("blob: create temp: %w", err)
	}
	tmpName := f.Name()
	cleanup := func() {
		f.Close()
		os.Remove(tmpName)
	}

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(&ctxReader{ctx: ctx, r: r}, maxBytes+1))
	if err != nil {
		cleanup()
		return Info{}, fmt.Errorf("blob: write payload: %w", err)
	}
	if n > maxBytes {
		cleanup()
		return Info{}, ErrTooLarge
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return Info{}, fmt.Errorf("blob: sync payload: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpName)
		return Info{}, fmt.Errorf("blob: close payload: %w", err)
	}

	now := time.Now().UTC()
	randBuf := make([]byte, 16)
	if _, err := rand.Read(randBuf); err != nil {
		os.Remove(tmpName)
		return Info{}, err
	}
	rel := path.Join(fmt.Sprintf("%d", appID), now.Format("2006"), now.Format("01"), hex.EncodeToString(randBuf)+".bin")
	abs, err := l.abs(rel)
	if err != nil {
		os.Remove(tmpName)
		return Info{}, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		os.Remove(tmpName)
		return Info{}, fmt.Errorf("blob: create payload dir: %w", err)
	}
	if err := os.Rename(tmpName, abs); err != nil {
		os.Remove(tmpName)
		return Info{}, fmt.Errorf("blob: move payload: %w", err)
	}
	return Info{RelPath: rel, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

func (l *Local) Open(ctx context.Context, key string) (io.ReadSeekCloser, time.Time, error) {
	abs, err := l.abs(key)
	if err != nil {
		return nil, time.Time{}, err
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, time.Time{}, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, time.Time{}, err
	}
	return f, info.ModTime(), nil
}

func (l *Local) PresignGet(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
	return "", ErrNotSupported
}

func (l *Local) Remove(ctx context.Context, key string) error {
	abs, err := l.abs(key)
	if err != nil {
		return err
	}
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// SweepTemp deletes abandoned upload temp files older than maxAge.
func (l *Local) SweepTemp(maxAge time.Duration) (int, error) {
	entries, err := os.ReadDir(l.tmp)
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-maxAge)
	removed := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".part") {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(l.tmp, e.Name())); err == nil {
			removed++
		}
	}
	return removed, nil
}

// abs joins key under the root and re-checks containment after cleaning.
func (l *Local) abs(key string) (string, error) {
	if key == "" || strings.Contains(key, "..") {
		return "", ErrInvalidPath
	}
	rootAbs, err := filepath.Abs(l.root)
	if err != nil {
		return "", err
	}
	targetAbs, err := filepath.Abs(filepath.Join(rootAbs, filepath.FromSlash(key)))
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	return targetAbs, nil
}
