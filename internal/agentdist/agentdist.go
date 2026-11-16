// Package agentdist embeds the agent binaries shipped with the desktop build.
//
// `make desktop` cross-compiles fireneb-ops-agent for linux/amd64 and
// linux/arm64 into bin/ before the Wails build. At first start the desktop app
// copies them into <data_dir>/updates, where the existing SSH installer and
// the agent self-update endpoint already look for versioned binaries.
package agentdist

import (
	"bytes"
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed all:bin
var assets embed.FS

// markerName remembers which files were seeded by the previous desktop build.
// The next start removes exactly those files before writing the current
// build, so stale agent versions cannot outlive an upgrade. User-uploaded
// agent files are left untouched.
const markerName = ".embedded-agents"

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

	marker := filepath.Join(dst, markerName)
	for _, name := range readMarker(marker) {
		if isAgentBinary(name) {
			_ = os.Remove(filepath.Join(dst, name))
		}
	}

	written := 0
	current := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !isAgentBinary(name) {
			continue
		}
		src, err := assets.ReadFile("bin/" + name)
		if err != nil {
			return written, err
		}
		current = append(current, name)
		target := filepath.Join(dst, name)
		if existing, err := os.ReadFile(target); err == nil && bytes.Equal(existing, src) {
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

	// Record the current set only after every file landed, so a failed seed
	// retries from the previous marker.
	_ = os.WriteFile(marker, []byte(strings.Join(current, "\n")+"\n"), 0o644)
	return written, nil
}

func readMarker(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	return names
}

// Names must stay in the form the update parser accepts:
// fireneb-ops-agent-<version>-<os>-<arch>.
func isAgentBinary(name string) bool {
	if !strings.HasPrefix(name, "fireneb-ops-agent-") {
		return false
	}
	return strings.Contains(name, "-linux-") || strings.HasSuffix(name, ".exe")
}
