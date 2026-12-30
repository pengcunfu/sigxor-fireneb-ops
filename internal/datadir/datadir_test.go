package datadir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestImportLegacyCopiesReadOnly(t *testing.T) {
	isolateUserConfig(t)
	base := t.TempDir()
	legacy := filepath.Join(base, "SigxorOps", "data")
	newDir := filepath.Join(base, AppDirName, "data")
	writeFile(t, filepath.Join(legacy, LegacyOpsDBFile), "db")
	writeFile(t, filepath.Join(legacy, LegacyOpsDBFile+"-wal"), "wal")
	writeFile(t, filepath.Join(legacy, "listen_port"), "18090")
	writeFile(t, filepath.Join(legacy, "blobs", "a.bin"), "blob")
	writeFile(t, filepath.Join(legacy, "logs", "old.log"), "log")
	writeFile(t, filepath.Join(legacy, "updates", "agent"), "bin")

	if err := ImportLegacy(newDir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		DBFile:          "db",
		DBFile + "-wal": "wal",
		"listen_port":   "18090",
		"blobs/a.bin":   "blob",
	} {
		got, err := os.ReadFile(filepath.Join(newDir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"logs", "updates"} {
		if _, err := os.Stat(filepath.Join(newDir, name)); !os.IsNotExist(err) {
			t.Errorf("%s should not be imported", name)
		}
	}
	// The old directory must remain untouched.
	if _, err := os.Stat(filepath.Join(legacy, LegacyOpsDBFile)); err != nil {
		t.Fatalf("legacy directory was modified: %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacy, "logs", "old.log")); err != nil {
		t.Fatalf("legacy logs were modified: %v", err)
	}

	// Second run is a no-op and never overwrites new data.
	if err := os.WriteFile(filepath.Join(newDir, DBFile), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ImportLegacy(newDir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(newDir, DBFile)); string(got) != "new" {
		t.Errorf("existing data overwritten: %q", got)
	}
}

func TestImportLegacyFromOlderDirectoryNames(t *testing.T) {
	cases := []struct {
		dirName string
		dbName  string
	}{
		{"SigXorOps", LegacyOpsDBFile},
		{"FirenebOps", LegacyDBFile},
		{"fireneb-ops", LegacyDBFile},
	}
	for _, tc := range cases {
		t.Run(tc.dirName, func(t *testing.T) {
			isolateUserConfig(t)
			base := t.TempDir()
			legacy := filepath.Join(base, tc.dirName, "data")
			newDir := filepath.Join(base, AppDirName, "data")
			writeFile(t, filepath.Join(legacy, tc.dbName), "old-db")
			writeFile(t, filepath.Join(legacy, tc.dbName+"-shm"), "old-shm")
			writeFile(t, filepath.Join(legacy, "listen_port"), "18091")

			if err := ImportLegacy(newDir); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(filepath.Join(newDir, DBFile)); string(got) != "old-db" {
				t.Errorf("%s = %q, want old-db", DBFile, got)
			}
			if got, _ := os.ReadFile(filepath.Join(newDir, DBFile+"-shm")); string(got) != "old-shm" {
				t.Errorf("%s-shm = %q, want old-shm", DBFile, got)
			}
			// Old directory stays untouched.
			if got, _ := os.ReadFile(filepath.Join(legacy, tc.dbName)); string(got) != "old-db" {
				t.Errorf("legacy db modified: %q", got)
			}
		})
	}
}

func TestImportLegacyPrefersMostRecentOldDirectory(t *testing.T) {
	isolateUserConfig(t)
	base := t.TempDir()
	// 避免 Windows 大小写不敏感导致 SigxorOps 与 SigXorOps 指向同一目录，
	// 这里用优先级第一与第三的目录名验证顺序。
	writeFile(t, filepath.Join(base, "SigxorOps", "data", LegacyOpsDBFile), "newer")
	writeFile(t, filepath.Join(base, "FirenebOps", "data", LegacyDBFile), "older")
	newDir := filepath.Join(base, AppDirName, "data")

	if err := ImportLegacy(newDir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(newDir, DBFile)); string(got) != "newer" {
		t.Errorf("%s = %q, want newer", DBFile, got)
	}
}

func TestImportLegacySkipsWhenNewDirectoryHasData(t *testing.T) {
	isolateUserConfig(t)
	base := t.TempDir()
	writeFile(t, filepath.Join(base, "SigxorOps", "data", LegacyOpsDBFile), "old")
	newDir := filepath.Join(base, AppDirName, "data")
	writeFile(t, filepath.Join(newDir, "keep.txt"), "keep")

	if err := ImportLegacy(newDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(newDir, DBFile)); !os.IsNotExist(err) {
		t.Errorf("legacy data imported into non-empty new directory")
	}
	if got, _ := os.ReadFile(filepath.Join(newDir, "keep.txt")); string(got) != "keep" {
		t.Errorf("existing file modified: %q", got)
	}
}

func TestImportLegacyIgnoresMissingDirectories(t *testing.T) {
	isolateUserConfig(t)
	base := t.TempDir()
	newDir := filepath.Join(base, AppDirName, "data")
	if err := ImportLegacy(newDir); err != nil {
		t.Fatalf("ImportLegacy with no legacy dirs: %v", err)
	}
	if _, err := os.Stat(newDir); !os.IsNotExist(err) {
		t.Errorf("new directory should not be created when nothing to import")
	}
}

func TestLegacyDirsOrderAndDedupe(t *testing.T) {
	isolateUserConfig(t)
	base := t.TempDir()
	dir := filepath.Join(base, AppDirName, "data")
	got := LegacyDirs(dir)
	for i, name := range LegacyDirNames {
		want := filepath.Join(base, name, "data")
		if got[i] != want {
			t.Errorf("LegacyDirs[%d] = %q, want %q", i, got[i], want)
		}
	}
	seen := map[string]bool{}
	for _, p := range got {
		if seen[p] {
			t.Errorf("duplicate legacy dir %q", p)
		}
		seen[p] = true
	}
}

func TestResolveExplicitAndEnv(t *testing.T) {
	t.Setenv(EnvDataDir, "")
	if got := Resolve("/tmp/custom"); got != "/tmp/custom" {
		t.Errorf("explicit = %q", got)
	}
	t.Setenv(EnvDataDir, "/tmp/env")
	if got := Resolve(""); got != "/tmp/env" {
		t.Errorf("env = %q", got)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// isolateUserConfig points os.UserConfigDir at a fresh temp dir so tests never
// pick up legacy data directories from the real user profile.
func isolateUserConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
}
