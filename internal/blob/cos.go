package blob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tencentyun/cos-go-sdk-v5"
)

// COS stores payloads in a Tencent Cloud object storage bucket. Downloads are
// served through short-lived presigned URLs so large files never pass through
// the Go process.
type COS struct {
	client       *cos.Client
	bucketURL    *url.URL
	prefix       string
	presignTTL   time.Duration
	tmp          string
	sse          string
	storageClass string
	secretID     string
	secretKey    string
}

// NewCOS validates the configuration and builds a COS client.
func NewCOS(cfg COSConfig, tempDir string) (*COS, error) {
	if strings.TrimSpace(cfg.Bucket) == "" {
		return nil, fmt.Errorf("blob: storage.cos.bucket is required")
	}
	if strings.TrimSpace(cfg.Region) == "" {
		return nil, fmt.Errorf("blob: storage.cos.region is required")
	}
	if strings.TrimSpace(cfg.SecretID) == "" || strings.TrimSpace(cfg.SecretKey) == "" {
		return nil, fmt.Errorf("blob: storage.cos.secret_id / secret_key are required")
	}
	u, err := buildBucketURL(cfg)
	if err != nil {
		return nil, err
	}
	ttl := cfg.PresignTTL
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if ttl < 30*time.Second {
		ttl = 30 * time.Second
	}
	if ttl > time.Hour {
		ttl = time.Hour
	}
	if strings.TrimSpace(tempDir) == "" {
		tempDir = filepath.Join(os.TempDir(), "sigxoroperations")
	}
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		return nil, fmt.Errorf("blob: create cos temp dir: %w", err)
	}
	transport := &cos.AuthorizationTransport{
		SecretID:  cfg.SecretID,
		SecretKey: cfg.SecretKey,
		Expire:    time.Hour,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 3 * time.Second,
		},
	}
	client := cos.NewClient(&cos.BaseURL{BucketURL: u}, &http.Client{Transport: transport})
	return &COS{
		client:       client,
		bucketURL:    u,
		prefix:       normalizePrefix(cfg.Prefix),
		presignTTL:   ttl,
		tmp:          tempDir,
		sse:          strings.TrimSpace(cfg.SSE),
		storageClass: strings.TrimSpace(cfg.StorageClass),
		secretID:     strings.TrimSpace(cfg.SecretID),
		secretKey:    strings.TrimSpace(cfg.SecretKey),
	}, nil
}

func buildBucketURL(cfg COSConfig) (*url.URL, error) {
	scheme := "https"
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if strings.HasPrefix(endpoint, "http://") {
		scheme = "http"
		endpoint = strings.TrimPrefix(endpoint, "http://")
	} else if strings.HasPrefix(endpoint, "https://") {
		endpoint = strings.TrimPrefix(endpoint, "https://")
	}
	if endpoint == "" {
		endpoint = fmt.Sprintf("cos.%s.myqcloud.com", strings.TrimSpace(cfg.Region))
	}
	endpoint = strings.TrimRight(endpoint, "/")
	raw := fmt.Sprintf("%s://%s.%s", scheme, strings.TrimSpace(cfg.Bucket), endpoint)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("blob: invalid COS bucket URL %q", raw)
	}
	return u, nil
}

func (c *COS) Info() BackendInfo {
	return BackendInfo{
		Kind:              "cos",
		Location:          c.bucketURL.String(),
		Prefix:            c.prefix,
		Presigned:         true,
		PresignTTLSeconds: int(c.presignTTL.Seconds()),
		DirectUpload:      true,
	}
}

// NewKey returns a fresh object key under the app's prefix.
func (c *COS) NewKey(appID uint) (string, error) {
	return newObjectKey(c.prefix, appID)
}

func (c *COS) Save(ctx context.Context, r io.Reader, appID uint, maxBytes int64) (Info, error) {
	if maxBytes <= 0 {
		return Info{}, fmt.Errorf("blob: maxBytes must be positive")
	}
	f, err := os.CreateTemp(c.tmp, "up-*.part")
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
		return Info{}, fmt.Errorf("blob: write temp payload: %w", err)
	}
	if n > maxBytes {
		cleanup()
		return Info{}, ErrTooLarge
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return Info{}, fmt.Errorf("blob: sync temp payload: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpName)
		return Info{}, fmt.Errorf("blob: close temp payload: %w", err)
	}
	defer os.Remove(tmpName)

	key, err := newObjectKey(c.prefix, appID)
	if err != nil {
		return Info{}, err
	}

	opt := &cos.ObjectPutOptions{
		ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{
			ContentType: "application/octet-stream",
		},
	}
	if c.sse != "" {
		opt.XCosServerSideEncryption = c.sse
	}
	if c.storageClass != "" {
		opt.XCosStorageClass = c.storageClass
	}
	if _, err := c.client.Object.PutFromFile(ctx, key, tmpName, opt); err != nil {
		return Info{}, fmt.Errorf("blob: upload to COS: %w", err)
	}
	return Info{RelPath: key, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

func (c *COS) Open(ctx context.Context, key string) (io.ReadSeekCloser, time.Time, error) {
	return nil, time.Time{}, ErrNotSupported
}

func (c *COS) PresignGet(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = c.presignTTL
	}
	cd := contentDisposition(filename)
	u, err := c.client.Object.GetPresignedURL3(ctx, http.MethodGet, key, ttl, &cos.ObjectGetOptions{
		ResponseContentType:        "application/octet-stream",
		ResponseContentDisposition: cd,
	})
	if err != nil {
		return "", fmt.Errorf("blob: presign COS URL: %w", err)
	}
	return u.String(), nil
}

// PresignPut returns a signed PUT URL for one server-generated key. The
// signature covers Content-Type and, when configured, SSE / storage class, so
// the client must send exactly the returned headers.
func (c *COS) PresignPut(ctx context.Context, key string, ttl time.Duration) (PresignedUpload, error) {
	if ttl <= 0 {
		ttl = UploadTTL
	}
	h := http.Header{}
	h.Set("Content-Type", "application/octet-stream")
	if c.sse != "" {
		h.Set("x-cos-server-side-encryption", c.sse)
	}
	if c.storageClass != "" {
		h.Set("x-cos-storage-class", c.storageClass)
	}
	u, err := c.client.Object.GetPresignedURL(ctx, http.MethodPut, key, c.secretID, c.secretKey, ttl,
		&cos.PresignedURLOptions{Header: &h})
	if err != nil {
		return PresignedUpload{}, fmt.Errorf("blob: presign COS upload: %w", err)
	}
	// HTTP header names are case-insensitive; lowercase them so shell clients
	// can reuse the keys verbatim with curl -H.
	headers := make(map[string]string, len(h))
	for k, values := range h {
		headers[strings.ToLower(k)] = strings.Join(values, ", ")
	}
	return PresignedUpload{
		Method:    http.MethodPut,
		URL:       u.String(),
		Headers:   headers,
		ExpiresAt: time.Now().Add(ttl).UTC(),
	}, nil
}

// Stat checks that a client upload exists and returns its size without
// downloading the payload.
func (c *COS) Stat(ctx context.Context, key string) (ObjectInfo, error) {
	resp, err := c.client.Object.Head(ctx, key, nil)
	if err != nil {
		if cos.IsNotFoundError(err) {
			return ObjectInfo{}, ErrObjectNotFound
		}
		return ObjectInfo{}, fmt.Errorf("blob: stat COS object: %w", err)
	}
	var size int64
	if v := resp.Header.Get("Content-Length"); v != "" {
		size, _ = strconv.ParseInt(v, 10, 64)
	}
	return ObjectInfo{
		Size: size,
		ETag: strings.Trim(resp.Header.Get("ETag"), `"`),
	}, nil
}

func (c *COS) Remove(ctx context.Context, key string) error {
	_, err := c.client.Object.Delete(ctx, key)
	if err != nil && !cos.IsNotFoundError(err) {
		return err
	}
	return nil
}

func (c *COS) SweepTemp(maxAge time.Duration) (int, error) {
	entries, err := os.ReadDir(c.tmp)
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
		if err := os.Remove(filepath.Join(c.tmp, e.Name())); err == nil {
			removed++
		}
	}
	return removed, nil
}

// contentDisposition emits RFC 5987 for non-ASCII filenames.
func contentDisposition(filename string) string {
	if filename == "" {
		filename = "backup.bin"
	}
	v := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	if v == "" {
		return `attachment; filename="backup.bin"`
	}
	return v
}
