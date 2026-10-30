package blob

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
)

func TestManagerLocalRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(Config{Backend: "local", LocalDir: filepath.Join(dir, "blobs"), TempDir: filepath.Join(dir, "tmp")})
	if msg := m.Error(); msg != "" {
		t.Fatalf("unexpected error: %s", msg)
	}
	if m.Info().Kind != "local" {
		t.Fatalf("info = %+v", m.Info())
	}
	info, err := m.Save(context.Background(), bytes.NewReader([]byte("hello")), 1, 1024)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	f, _, err := m.Open(context.Background(), info.RelPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	f.Close()
	if err := m.Remove(context.Background(), info.RelPath); err != nil {
		t.Fatalf("Remove: %v", err)
	}
}

func TestManagerKeepsOldBackendOnBadReload(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(Config{Backend: "local", LocalDir: filepath.Join(dir, "blobs"), TempDir: filepath.Join(dir, "tmp")})
	if m.Error() != "" {
		t.Fatal(m.Error())
	}
	bad := Config{Backend: "cos", COS: COSConfig{Bucket: "", Region: "ap-guangzhou"}, TempDir: filepath.Join(dir, "tmp")}
	if err := m.Reload(bad); err == nil {
		t.Fatal("expected reload error")
	}
	if m.Info().Kind != "local" || m.Error() != "" {
		t.Fatalf("manager changed after failed reload: %+v %s", m.Info(), m.Error())
	}
}

func TestManagerBrokenConfigIsReported(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(Config{Backend: "cos", COS: COSConfig{Region: "ap-guangzhou"}, TempDir: filepath.Join(dir, "tmp")})
	if m.Error() == "" {
		t.Fatal("expected configuration error")
	}
	if m.Info().Kind != "cos" {
		t.Fatalf("info = %+v", m.Info())
	}
	if _, err := m.Save(context.Background(), bytes.NewReader([]byte("x")), 1, 10); err == nil {
		t.Fatal("Save should fail while misconfigured")
	}
}
