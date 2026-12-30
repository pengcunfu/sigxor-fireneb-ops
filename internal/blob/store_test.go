package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Local {
	t.Helper()
	st, err := NewLocal(filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	return st
}

func TestSaveOpenRemove(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	payload := []byte("hello sigxoroperations 备份")
	info, err := st.Save(ctx, bytes.NewReader(payload), 42, 1024)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if info.Size != int64(len(payload)) {
		t.Fatalf("size = %d", info.Size)
	}
	sum := sha256.Sum256(payload)
	if info.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha mismatch")
	}
	if filepath.Ext(info.RelPath) != ".bin" {
		t.Fatalf("rel path = %q", info.RelPath)
	}
	f, _, err := st.Open(ctx, info.RelPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, _ := io.ReadAll(f)
	f.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload round-trip mismatch")
	}
	if err := st.Remove(ctx, info.RelPath); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, _, err := st.Open(ctx, info.RelPath); !os.IsNotExist(err) {
		t.Fatalf("expected file removed, got %v", err)
	}
}

func TestTooLargeLeavesNoTempFile(t *testing.T) {
	st := newTestStore(t)
	_, err := st.Save(context.Background(), bytes.NewReader([]byte("1234")), 1, 3)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	entries, err := os.ReadDir(filepath.Join(st.Root(), "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temp dir not clean: %v", entries)
	}
}

func TestPathTraversalRejected(t *testing.T) {
	st := newTestStore(t)
	for _, key := range []string{"../escape.bin", "a/../../escape.bin", ""} {
		if _, _, err := st.Open(context.Background(), key); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("Open(%q) err = %v, want ErrInvalidPath", key, err)
		}
	}
}

func TestSweepTemp(t *testing.T) {
	st := newTestStore(t)
	tmpDir := filepath.Join(st.Root(), "tmp")
	old := filepath.Join(tmpDir, "old.part")
	if err := os.WriteFile(old, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	n, err := st.SweepTemp(24 * time.Hour)
	if err != nil {
		t.Fatalf("SweepTemp: %v", err)
	}
	if n != 1 {
		t.Fatalf("removed = %d, want 1", n)
	}
}

func TestLocalPresignUnsupported(t *testing.T) {
	st := newTestStore(t)
	if _, err := st.PresignGet(context.Background(), "a.bin", "a.bin", time.Minute); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("err = %v", err)
	}
	if st.Info().Kind != "local" {
		t.Fatalf("info = %+v", st.Info())
	}
}
