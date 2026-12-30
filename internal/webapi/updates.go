package webapi

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// Agent update distribution: admin uploads versioned binaries under
// <data_dir>/updates, agents poll check and download with their agent key.
// Filename convention: sigxor-ops-agent-<version>-<os>-<arch>[.exe] — the
// version, OS and arch are parsed out of the name. The legacy smon-agent
// prefixes (smon-agent, fireneb-ops-agent) are still accepted so agents
// installed before earlier renames keep self-updating.

var updateNameRe = regexp.MustCompile(`^((?:smon|fireneb-ops|sigxor-ops)-agent)-([A-Za-z0-9._+~-]+)-([a-z0-9]+)-([a-z0-9]+)(\.exe)?$`)

type updateFile struct {
	Filename   string `json:"filename"`
	Version    string `json:"version"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	Size       int64  `json:"size"`
	UploadedAt string `json:"uploadedAt"`
}

func (s *Server) updatesDir() string { return filepath.Join(s.cfg.DataDir, "updates") }

// listUpdates returns the update files sorted newest first.
func (s *Server) listUpdates() ([]updateFile, error) {
	entries, err := os.ReadDir(s.updatesDir())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []updateFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		u, ok := parseUpdateName(e.Name())
		if !ok {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		u.Size = info.Size()
		u.UploadedAt = info.ModTime().UTC().Format("2006-01-02T15:04:05Z")
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].OS != out[j].OS {
			return out[i].OS < out[j].OS
		}
		if out[i].Arch != out[j].Arch {
			return out[i].Arch < out[j].Arch
		}
		return versionLess(out[j].Version, out[i].Version)
	})
	return out, nil
}

func parseUpdateName(name string) (updateFile, bool) {
	m := updateNameRe.FindStringSubmatch(name)
	if m == nil {
		return updateFile{}, false
	}
	return updateFile{Filename: name, Version: m[2], OS: m[3], Arch: m[4]}, true
}

// versionLess compares dotted numeric versions; non-numeric tails fall back
// to string comparison. Equal returns false.
func versionLess(a, b string) bool {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var av, bv int
		var arest, brest string
		if i < len(as) {
			av, arest = splitNum(as[i])
		}
		if i < len(bs) {
			bv, brest = splitNum(bs[i])
		}
		if av != bv {
			return av < bv
		}
		if arest != brest {
			return arest < brest
		}
	}
	return false
}

func splitNum(s string) (int, string) {
	n := 0
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		n = n*10 + int(s[i]-'0')
		i++
	}
	return n, s[i:]
}

// adminListUpdates lists uploaded agent binaries.
func (s *Server) adminListUpdates(w http.ResponseWriter, r *http.Request) {
	items, err := s.listUpdates()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取更新目录失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// adminUploadUpdate stores one agent binary. 64 MiB is plenty for a Go
// agent; the MaxUploadBytes backup limit does not apply here.
func (s *Server) adminUploadUpdate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "上传格式错误")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "缺少 file 字段")
		return
	}
	defer file.Close()
	name := filepath.Base(header.Filename)
	if _, ok := parseUpdateName(name); !ok {
		writeError(w, http.StatusBadRequest,
			`文件名必须符合 sigxor-ops-agent-<版本>-<os>-<arch>[.exe]，例如 sigxor-ops-agent-1.2.0-linux-amd64`)
		return
	}
	if err := os.MkdirAll(s.updatesDir(), 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "创建更新目录失败")
		return
	}
	dst, err := os.Create(filepath.Join(s.updatesDir(), name))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存文件失败")
		return
	}
	defer dst.Close()
	if _, err := io.Copy(dst, file); err != nil {
		writeError(w, http.StatusInternalServerError, "写入文件失败")
		return
	}
	u, _ := parseUpdateName(name)
	writeJSON(w, http.StatusOK, u)
}

// adminDeleteUpdate removes one binary.
func (s *Server) adminDeleteUpdate(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("name"))
	if _, ok := parseUpdateName(name); !ok {
		writeError(w, http.StatusBadRequest, "文件名不合法")
		return
	}
	if err := os.Remove(filepath.Join(s.updatesDir(), name)); err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "文件不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "删除失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// agentUpdateCheck reports whether a newer build exists for the agent's
// platform. Agents authenticate with their X-Agent-Key.
func (s *Server) agentUpdateCheck(w http.ResponseWriter, r *http.Request) {
	version := r.URL.Query().Get("version")
	osName := r.URL.Query().Get("os")
	if osName == "" {
		osName = runtime.GOOS
	}
	arch := r.URL.Query().Get("arch")
	if arch == "" {
		arch = runtime.GOARCH
	}
	items, err := s.listUpdates()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取更新目录失败")
		return
	}
	var latest *updateFile
	for i := range items {
		u := &items[i]
		if u.OS != osName || u.Arch != arch {
			continue
		}
		if version == "" || versionLess(version, u.Version) {
			if latest == nil || versionLess(latest.Version, u.Version) {
				latest = u
			}
		}
	}
	if latest == nil {
		writeJSON(w, http.StatusOK, map[string]any{"available": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available": true,
		"version":   latest.Version,
		"filename":  latest.Filename,
		"size":      latest.Size,
		"url":       fmt.Sprintf("/api/v1/agent/update/download/%s", latest.Filename),
	})
}

// agentUpdateDownload streams the binary; the name is whitelist-parsed so no
// traversal is possible.
func (s *Server) agentUpdateDownload(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("name"))
	u, ok := parseUpdateName(name)
	if !ok {
		writeError(w, http.StatusBadRequest, "文件名不合法")
		return
	}
	path := filepath.Join(s.updatesDir(), name)
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "文件不存在")
		return
	}
	defer f.Close()
	info, _ := f.Stat()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	w.Header().Set("X-Update-Version", u.Version)
	_, _ = io.Copy(w, f)
}
