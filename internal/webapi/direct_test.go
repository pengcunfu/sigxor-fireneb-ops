package webapi_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"SigxorOperations/internal/blob"
)

type fakeDirect struct {
	size    int64
	key     string
	removed []string
}

func (f *fakeDirect) NewKey(appID uint) (string, error) {
	f.key = fmt.Sprintf("cos/%d/test.bin", appID)
	return f.key, nil
}

func (f *fakeDirect) PresignPut(_ context.Context, key string, ttl time.Duration) (blob.PresignedUpload, error) {
	return blob.PresignedUpload{
		Method:    http.MethodPut,
		URL:       "https://cos.example.com/" + key,
		Headers:   map[string]string{"content-type": "application/octet-stream"},
		ExpiresAt: time.Now().Add(ttl).UTC(),
	}, nil
}

func (f *fakeDirect) Stat(context.Context, string) (blob.ObjectInfo, error) {
	if f.size < 0 {
		return blob.ObjectInfo{}, blob.ErrObjectNotFound
	}
	return blob.ObjectInfo{Size: f.size}, nil
}

type fakeBlobs struct{ direct *fakeDirect }

func (f *fakeBlobs) Info() blob.BackendInfo {
	return blob.BackendInfo{Kind: "cos", DirectUpload: true, Presigned: true, PresignTTLSeconds: 300}
}
func (f *fakeBlobs) Error() string            { return "" }
func (f *fakeBlobs) Reload(blob.Config) error { return nil }
func (f *fakeBlobs) Save(context.Context, io.Reader, uint, int64) (blob.Info, error) {
	return blob.Info{}, blob.ErrNotSupported
}
func (f *fakeBlobs) Open(context.Context, string) (io.ReadSeekCloser, time.Time, error) {
	return nil, time.Time{}, blob.ErrNotSupported
}
func (f *fakeBlobs) PresignGet(context.Context, string, string, time.Duration) (string, error) {
	return "", blob.ErrNotSupported
}
func (f *fakeBlobs) Remove(_ context.Context, key string) error {
	f.direct.removed = append(f.direct.removed, key)
	return nil
}
func (f *fakeBlobs) SweepTemp(time.Duration) (int, error) { return 0, nil }
func (f *fakeBlobs) Direct() (blob.DirectBackend, error)  { return f.direct, nil }

func TestDirectUploadFlow(t *testing.T) {
	direct := &fakeDirect{size: 11}
	h := newHarnessWith(t, &fakeBlobs{direct: direct})
	token := h.login()
	appID := h.createApp(token, "direct-app")
	key := h.createKey(token, appID)

	sum := sha256.Sum256([]byte("hello world"))
	sha := hex.EncodeToString(sum[:])

	status, session := h.do("POST", "/api/v1/backups/presign", key, map[string]any{
		"filename": "order.sql.gz",
		"kind":     "mysql_dump",
		"size":     11,
		"sha256":   sha,
		"source":   "srv-1",
		"note":     "direct",
		"metadata": map[string]any{"db": "order"},
	})
	if status != http.StatusOK || session["key"] != direct.key {
		t.Fatalf("presign = %d %v", status, session)
	}
	if session["url"] != "https://cos.example.com/"+direct.key {
		t.Fatalf("presign url = %v", session["url"])
	}
	if n, _ := h.cfg.Pending.Count(); n != 1 {
		t.Fatalf("pending after presign = %d", n)
	}

	status, b := h.do("POST", "/api/v1/backups/complete", key, map[string]any{"key": direct.key})
	if status != http.StatusCreated {
		t.Fatalf("complete = %d %v", status, b)
	}
	if b["storageBackend"] != "cos" || b["size"].(float64) != 11 || b["sha256"] != sha {
		t.Fatalf("backup = %v", b)
	}
	if b["note"] != "direct" || b["filename"] != "order.sql.gz" {
		t.Fatalf("backup metadata = %v", b)
	}
	if meta, ok := b["metadata"].(map[string]any); !ok || meta["db"] != "order" {
		t.Fatalf("backup metadata json = %v", b["metadata"])
	}
	if n, _ := h.cfg.Pending.Count(); n != 0 {
		t.Fatalf("pending after complete = %d", n)
	}

	// A session can only be completed once.
	if status, _ := h.do("POST", "/api/v1/backups/complete", key, map[string]any{"key": direct.key}); status != http.StatusNotFound {
		t.Fatalf("second complete = %d", status)
	}

	// Multipart is refused on direct-capable storage.
	if status, _ := h.upload(key, map[string]string{"kind": "file"}, "x.bin", []byte("x")); status != http.StatusConflict {
		t.Fatalf("multipart on cos = %d", status)
	}
}

func TestDirectUploadSizeMismatchCleansUp(t *testing.T) {
	direct := &fakeDirect{size: 5}
	h := newHarnessWith(t, &fakeBlobs{direct: direct})
	token := h.login()
	appID := h.createApp(token, "direct-mismatch")
	key := h.createKey(token, appID)

	status, session := h.do("POST", "/api/v1/backups/presign", key, map[string]any{
		"filename": "x.bin", "size": 11,
	})
	if status != http.StatusOK {
		t.Fatalf("presign = %d %v", status, session)
	}
	status, body := h.do("POST", "/api/v1/backups/complete", key, map[string]any{"key": direct.key})
	if status != http.StatusBadRequest {
		t.Fatalf("complete mismatch = %d %v", status, body)
	}
	if len(direct.removed) != 1 || direct.removed[0] != direct.key {
		t.Fatalf("removed = %v", direct.removed)
	}
	if n, _ := h.cfg.Pending.Count(); n != 0 {
		t.Fatalf("pending after mismatch = %d", n)
	}
}

func TestDirectUploadCrossAppIsolation(t *testing.T) {
	direct := &fakeDirect{size: 11}
	h := newHarnessWith(t, &fakeBlobs{direct: direct})
	token := h.login()
	keyA := h.createKey(token, h.createApp(token, "owner-app"))
	keyB := h.createKey(token, h.createApp(token, "other-app"))

	status, session := h.do("POST", "/api/v1/backups/presign", keyA, map[string]any{
		"filename": "x.bin", "size": 11,
	})
	if status != http.StatusOK {
		t.Fatalf("presign = %d %v", status, session)
	}
	if status, _ := h.do("POST", "/api/v1/backups/complete", keyB, map[string]any{"key": direct.key}); status != http.StatusNotFound {
		t.Fatalf("other app completed session = %d", status)
	}
}
