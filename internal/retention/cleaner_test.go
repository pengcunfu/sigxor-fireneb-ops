package retention

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"SigxorOperations/internal/blob"
	"SigxorOperations/internal/storage"
)

type fakeBackend struct {
	kind    string
	removed []string
}

func (f *fakeBackend) Save(context.Context, io.Reader, uint, int64) (blob.Info, error) {
	return blob.Info{}, nil
}
func (f *fakeBackend) Open(context.Context, string) (io.ReadSeekCloser, time.Time, error) {
	return nil, time.Time{}, blob.ErrNotSupported
}
func (f *fakeBackend) PresignGet(context.Context, string, string, time.Duration) (string, error) {
	return "", blob.ErrNotSupported
}
func (f *fakeBackend) Remove(_ context.Context, key string) error {
	f.removed = append(f.removed, key)
	return nil
}
func (f *fakeBackend) SweepTemp(time.Duration) (int, error) { return 0, nil }
func (f *fakeBackend) Info() blob.BackendInfo               { return blob.BackendInfo{Kind: f.kind} }

func TestSweepPendingRemovesAbandonedObjects(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })

	pending := storage.NewPendingUploadStore(db)
	now := time.Now().UTC()
	stale := &storage.PendingUpload{
		AppID: 1, ObjectKey: "1/2026/10/old.bin", StorageBackend: "cos",
		Kind: storage.KindFile, Filename: "old.bin", Size: 3,
		CreatedAt: now.Add(-pendingMaxAge - time.Hour),
	}
	fresh := &storage.PendingUpload{
		AppID: 1, ObjectKey: "1/2026/10/new.bin", StorageBackend: "cos",
		Kind: storage.KindFile, Filename: "new.bin", Size: 3,
		CreatedAt: now,
	}
	for _, p := range []*storage.PendingUpload{stale, fresh} {
		if err := pending.Create(p); err != nil {
			t.Fatal(err)
		}
	}

	backend := &fakeBackend{kind: "cos"}
	c := &Cleaner{Pending: pending, Blobs: backend, Log: slog.Default()}
	c.SweepPending(now)

	if len(backend.removed) != 1 || backend.removed[0] != stale.ObjectKey {
		t.Fatalf("removed = %v", backend.removed)
	}
	if n, _ := pending.Count(); n != 1 {
		t.Fatalf("pending count = %d, want 1", n)
	}
	if _, err := pending.GetByKey(fresh.ObjectKey); err != nil {
		t.Fatalf("fresh session should remain: %v", err)
	}
}

func TestSweepPendingSkipsObjectsFromAnotherBackend(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })

	pending := storage.NewPendingUploadStore(db)
	now := time.Now().UTC()
	if err := pending.Create(&storage.PendingUpload{
		AppID: 1, ObjectKey: "old-local-key", StorageBackend: "local",
		Kind: storage.KindFile, Filename: "x.bin", Size: 1,
		CreatedAt: now.Add(-pendingMaxAge - time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{kind: "cos"}
	c := &Cleaner{Pending: pending, Blobs: backend, Log: slog.Default()}
	c.SweepPending(now)

	if len(backend.removed) != 0 {
		t.Fatalf("removed = %v, want none", backend.removed)
	}
	if n, _ := pending.Count(); n != 0 {
		t.Fatalf("pending count = %d, want 0", n)
	}
}
