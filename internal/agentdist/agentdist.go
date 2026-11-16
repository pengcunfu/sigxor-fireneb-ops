// Package agentdist embeds the agent binaries shipped with the desktop build.
//
// `make desktop` cross-compiles fireneb-ops-agent for linux/amd64 and
// linux/arm64 into bin/ before the Wails build. At first start the desktop app
// copies them into <data_dir>/updates, where the existing SSH installer and
// the agent self-update endpoint already look for versioned binaries.
package agentdist

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed all:bin
var assets embed.FS

// Seed copies embedded agent builds into dst (normally <data_dir>/updates).
// It returns how many files were written. Missing directories are created.
func Seed(dst string) (int, error) {
	entries, err := fs.ReadDir(assets, "bin")
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}

	written := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !isAgentBinary(name) {
			continue
		}
		src, err := assets.ReadFile("bin/" + name)
		if err != nil {
			return written, err
		}
		target := filepath.Join(dst, name)
		if info, err := os.Stat(target); err == nil && info.Size() == int64(len(src)) {
			continue
		}
		tmp := target + ".tmp"
		if err := os.WriteFile(tmp, src, 0o644); err != nil {
			return written, err
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			return written, err
		}
		written++
	}
	return written, nil
}

// Names must stay in the form the update parser accepts:
// fireneb-ops-agent-<version>-<os>-<arch>.
func isAgentBinary(name string) bool {
	if !strings.HasPrefix(name, "fireneb-ops-agent-") {
		return false
	}
	return strings.Contains(name, "-linux-") || strings.HasSuffix(name, ".exe")
}
