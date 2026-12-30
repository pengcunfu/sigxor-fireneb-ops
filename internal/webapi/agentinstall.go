package webapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"

	"SigxorOperations/internal/sshutil"
)

// Agent install over SSH. The admin triggers it from a host's detail page;
// the platform connects with the SSH credentials captured at creation, uploads
// a binary from <data_dir>/updates, writes agent.yaml plus a systemd unit and
// starts sigxor-ops-agent.
const (
	agentService = "sigxor-ops-agent"
	// legacyAgentService is the systemd service name used before the rename.
	// It is disabled during install so it does not keep reporting alongside
	// the renamed service.
	legacyAgentService = "fireneb-ops-agent"
	agentBinary        = "/usr/local/bin/" + agentService
	agentConfigDir     = "/etc/" + agentService
	agentConfig        = agentConfigDir + "/agent.yaml"
	agentUnit          = "/etc/systemd/system/" + agentService + ".service"
	agentStateDir      = "/var/lib/" + agentService
)

type installStep struct {
	Step   string `json:"step"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type installAgentRequest struct {
	// ServerURL is the address the remote agent should report to. The UI
	// sends the admin origin; empty falls back to the request origin.
	ServerURL string `json:"serverUrl"`
	// Filename optionally pins an uploaded binary. Empty picks the newest
	// build matching the remote OS/arch.
	Filename string `json:"filename"`
}

type remoteAgentConfig struct {
	ServerURL          string `yaml:"server_url"`
	AgentKey           string `yaml:"agent_key"`
	IntervalSec        int    `yaml:"interval_sec"`
	ProcessIntervalSec int    `yaml:"process_interval_sec"`
	ServiceIntervalSec int    `yaml:"service_interval_sec"`
	ProcessTopN        int    `yaml:"process_top_n"`
	IDFile             string `yaml:"id_file"`
}

func (s *Server) installAgent(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "服务器 ID 无效")
		return
	}
	host, err := s.cfg.Hosts.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "服务器不存在")
		return
	}
	if host.SSHHost == "" {
		writeError(w, http.StatusBadRequest, "该服务器未登记 SSH 信息，无法远程安装")
		return
	}
	password, err := s.secrets.Open(host.SSHPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "解密 SSH 密码失败，jwt_secret 可能已更换")
		return
	}
	privateKey, err := s.secrets.Open(host.SSHPrivateKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "解密 SSH 私钥失败，jwt_secret 可能已更换")
		return
	}
	var req installAgentRequest
	if err := decodeJSON(r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	var serverURL string
	if s.cfg.Desktop {
		// The desktop app is normally behind NAT, so remote agents cannot
		// reach it directly. They report to 127.0.0.1 on the server and the
		// desktop forwards that port back over its own SSH connection.
		if s.cfg.AgentServerURL == nil {
			writeError(w, http.StatusServiceUnavailable, "桌面版未启用 SSH 回连隧道")
			return
		}
		serverURL = strings.TrimRight(s.cfg.AgentServerURL(host.ID), "/")
		if serverURL == "" {
			state, msg := "", ""
			if s.cfg.TunnelStatus != nil {
				state, msg = s.cfg.TunnelStatus(host.ID)
			}
			detail := "SSH 回连隧道尚未就绪"
			if state != "" {
				detail += "（" + state + "）"
			}
			if msg != "" {
				detail += "：" + msg
			}
			writeError(w, http.StatusServiceUnavailable, detail+"，请稍后重试")
			return
		}
	} else {
		serverURL, err = normalizeServerURL(req.ServerURL, r)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	steps := []installStep{}
	result := func(ok bool, msg string, extra map[string]any) {
		out := map[string]any{"ok": ok, "steps": steps, "serverUrl": serverURL}
		if msg != "" {
			out["error"] = msg
		}
		for k, v := range extra {
			out[k] = v
		}
		writeJSON(w, http.StatusOK, out)
	}
	fail := func(step string, err error) {
		detail := ""
		if err != nil {
			detail = truncateOutput(err.Error())
		}
		steps = append(steps, installStep{Step: step, OK: false, Detail: detail})
		result(false, step+"："+detail, nil)
	}

	auths, err := sshAuthMethods(password, privateKey)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	addr := net.JoinHostPort(host.SSHHost, strconv.Itoa(host.SSHPort))
	client, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User:    host.SSHUser,
		Auth:    auths,
		Timeout: 15 * time.Second,
		// The platform does not yet pin remote host keys; operators are
		// expected to reach servers over a trusted network or tunnel.
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		fail("连接 SSH", fmt.Errorf("%s: %w", addr, err))
		return
	}
	defer client.Close()
	steps = append(steps, installStep{Step: "连接 SSH", OK: true, Detail: addr})

	runner := &sshRunner{client: client}

	uname, err := runner.run("uname -s")
	if err != nil {
		fail("检查目标系统", err)
		return
	}
	if osName := strings.ToLower(strings.TrimSpace(uname)); osName != "linux" {
		fail("检查目标系统", fmt.Errorf("仅支持 Linux（systemd），当前为 %s", strings.TrimSpace(uname)))
		return
	}
	machine, err := runner.run("uname -m")
	if err != nil {
		fail("检查目标系统", err)
		return
	}
	arch := mapRemoteArch(machine)
	if arch == "" {
		fail("检查目标系统", fmt.Errorf("不支持的 CPU 架构 %s", strings.TrimSpace(machine)))
		return
	}
	if _, err := runner.run("command -v systemctl"); err != nil {
		fail("检查目标系统", errors.New("目标服务器没有 systemd（找不到 systemctl）"))
		return
	}
	steps = append(steps, installStep{Step: "检查目标系统", OK: true, Detail: "linux/" + arch})

	uid, err := runner.run("id -u")
	if err != nil {
		fail("检查权限", err)
		return
	}
	runner.sudo = strings.TrimSpace(uid) != "0"
	if runner.sudo {
		if _, err := runner.run("sudo -n true"); err != nil {
			fail("检查权限", fmt.Errorf("SSH 用户 %s 不是 root，且没有免密 sudo 权限", host.SSHUser))
			return
		}
		steps = append(steps, installStep{Step: "检查权限", OK: true, Detail: "通过免密 sudo 提权"})
	} else {
		steps = append(steps, installStep{Step: "检查权限", OK: true, Detail: "root"})
	}

	binary, binaryPath, err := s.pickAgentBinary("linux", arch, req.Filename)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	steps = append(steps, installStep{Step: "选择安装包", OK: true, Detail: binary.Filename})

	if _, err := runner.runPrivileged(fmt.Sprintf("mkdir -p %s %s", agentConfigDir, agentStateDir)); err != nil {
		fail("创建目录", err)
		return
	}
	// Upload to a staging path and rename into place. The old agent may still
	// be running from /usr/local/bin/sigxor-ops-agent; writing that path
	// directly fails with ETXTBSY on Linux, while rename replaces the inode
	// and lets systemd restart pick up the new binary.
	staging := agentBinary + ".new"
	if err := runner.upload(binaryPath, staging); err != nil {
		fail("上传二进制", err)
		return
	}
	if _, err := runner.runPrivileged(fmt.Sprintf(
		"chmod 0755 %s && chown root:root %s && mv -f %s %s", staging, staging, staging, agentBinary)); err != nil {
		fail("上传二进制", err)
		return
	}
	steps = append(steps, installStep{Step: "上传二进制", OK: true, Detail: binary.Filename})

	plainKey, _, err := s.cfg.AgentKeys.Create(host.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "生成 agent key 失败")
		return
	}
	cfgBytes, err := yaml.Marshal(remoteAgentConfig{
		ServerURL:          serverURL,
		AgentKey:           plainKey,
		IntervalSec:        30,
		ProcessIntervalSec: 60,
		ServiceIntervalSec: 60,
		ProcessTopN:        10,
		IDFile:             agentStateDir + "/agent.id",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "生成 agent 配置失败")
		return
	}

	if err := runner.writeFile(agentConfig, cfgBytes, 0o644); err != nil {
		fail("写入配置", err)
		return
	}
	steps = append(steps, installStep{Step: "写入配置", OK: true, Detail: agentConfig})

	if err := runner.writeFile(agentUnit, []byte(agentUnitContents()), 0o644); err != nil {
		fail("写入 systemd 服务", err)
		return
	}
	steps = append(steps, installStep{Step: "写入 systemd 服务", OK: true, Detail: agentUnit})

	// Best-effort cleanup of the pre-rename service (BRAND-08).
	_, _ = runner.runPrivileged(fmt.Sprintf(
		"systemctl disable --now %s 2>/dev/null || true; rm -f /etc/systemd/system/%s.service",
		legacyAgentService, legacyAgentService))

	out, err := runner.runPrivileged(fmt.Sprintf(
		"systemctl daemon-reload && systemctl enable %s && systemctl restart %s", agentService, agentService))
	if err != nil {
		fail("启动服务", fmt.Errorf("%w: %s", err, out))
		return
	}
	steps = append(steps, installStep{Step: "启动服务", OK: true, Detail: "systemctl enable --now " + agentService})

	state, err := runner.run(fmt.Sprintf("systemctl is-active %s", agentService))
	state = strings.TrimSpace(state)
	if err != nil || state != "active" {
		fail("校验状态", fmt.Errorf("systemctl is-active 返回 %q", state))
		return
	}
	steps = append(steps, installStep{Step: "校验状态", OK: true, Detail: "active"})

	result(true, "", map[string]any{
		"service":  agentService,
		"filename": binary.Filename,
		"version":  binary.Version,
	})
}

// pickAgentBinary resolves the uploaded binary to install. When filename is
// empty the newest build for os/arch wins.
func (s *Server) pickAgentBinary(osName, arch, filename string) (updateFile, string, error) {
	if filename != "" {
		u, ok := parseUpdateName(filepath.Base(filename))
		if !ok {
			return updateFile{}, "", errors.New("安装包文件名不合法")
		}
		if u.OS != osName || u.Arch != arch {
			return updateFile{}, "", fmt.Errorf("安装包 %s 与目标平台 linux/%s 不匹配", filename, arch)
		}
		p := filepath.Join(s.updatesDir(), u.Filename)
		if _, err := os.Stat(p); err != nil {
			return updateFile{}, "", errors.New("安装包不存在，请先上传 agent 二进制")
		}
		return u, p, nil
	}
	items, err := s.listUpdates()
	if err != nil {
		return updateFile{}, "", errors.New("读取更新目录失败")
	}
	var latest *updateFile
	for i := range items {
		u := &items[i]
		if u.OS != osName || u.Arch != arch {
			continue
		}
		if latest == nil || versionLess(latest.Version, u.Version) {
			latest = u
		}
	}
	if latest == nil {
		return updateFile{}, "", fmt.Errorf(
			"更新目录中没有 linux/%s 的 agent 二进制，请先上传 %s-<版本>-linux-%s", arch, agentService, arch)
	}
	return *latest, filepath.Join(s.updatesDir(), latest.Filename), nil
}

func (r *sshRunner) upload(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	out, err := r.runPrivilegedInput("tee "+dst+" > /dev/null", f)
	if err != nil {
		// CombinedOutput carries the real reason (for example ETXTBSY or a
		// full disk); surface it in the install step instead of a bare exit 1.
		if detail := truncateOutput(out); detail != "" {
			return fmt.Errorf("%w: %s", err, detail)
		}
		return err
	}
	return nil
}

func (r *sshRunner) writeFile(dst string, data []byte, mode os.FileMode) error {
	if _, err := r.runPrivilegedInput("tee "+dst+" > /dev/null", bytes.NewReader(data)); err != nil {
		return err
	}
	_, err := r.runPrivileged(fmt.Sprintf("chmod %04o %s && chown root:root %s", mode, dst, dst))
	return err
}

type sshRunner struct {
	client *ssh.Client
	sudo   bool
}

func (r *sshRunner) run(cmd string) (string, error) {
	return r.runInput(cmd, nil)
}

func (r *sshRunner) runInput(cmd string, stdin io.Reader) (string, error) {
	session, err := r.client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	if stdin != nil {
		session.Stdin = stdin
	}
	out, err := session.CombinedOutput(cmd)
	return string(out), err
}

func (r *sshRunner) runPrivileged(cmd string) (string, error) {
	return r.runPrivilegedInput(cmd, nil)
}

func (r *sshRunner) runPrivilegedInput(cmd string, stdin io.Reader) (string, error) {
	if r.sudo {
		cmd = "sudo -n " + cmd
	}
	return r.runInput(cmd, stdin)
}

// sshAuthMethods keeps the historical package-local name while delegating to
// the shared helper used by the desktop tunnel manager.
func sshAuthMethods(password, privateKey string) ([]ssh.AuthMethod, error) {
	return sshutil.AuthMethods(password, privateKey)
}

func mapRemoteArch(machine string) string {
	switch strings.ToLower(strings.TrimSpace(machine)) {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	case "i386", "i686":
		return "386"
	}
	return ""
}

func normalizeServerURL(raw string, r *http.Request) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = requestOrigin(r)
	}
	if strings.ContainsAny(raw, "\r\n") {
		return "", errors.New("serverUrl 非法")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("serverUrl 必须是 http 或 https 地址")
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/"), nil
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if v := firstHeaderValue(r.Header.Get("X-Forwarded-Proto")); v != "" {
		scheme = v
	}
	host := r.Host
	if v := firstHeaderValue(r.Header.Get("X-Forwarded-Host")); v != "" {
		host = v
	}
	return scheme + "://" + host
}

func firstHeaderValue(v string) string {
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

func truncateOutput(s string) string {
	s = strings.TrimSpace(s)
	const max = 2000
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

func agentUnitContents() string {
	return `[Unit]
Description=SigxorOperations Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=nobody
ExecStart=` + agentBinary + ` -c ` + agentConfig + `
Restart=on-failure
RestartSec=10
StateDirectory=` + agentService + `
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true

[Install]
WantedBy=multi-user.target
`
}
