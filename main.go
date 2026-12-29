//go:build desktop || dev

// Command fireneb-ops wraps the SigXorOps platform in a native Wails window.
//
// The platform still runs as a normal local HTTP server (bound to 127.0.0.1 on
// an ephemeral port); the WebView is redirected to that origin so every
// existing feature keeps working unchanged: SPA routing, cookie sessions,
// downloads and the browser SSH terminal's WebSocket.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"databak/internal/app"
	"databak/internal/config"
)

// version is stamped at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	dataDirFlag := flag.String("data-dir", "", "override the desktop data directory")
	flag.Parse()

	dataDir := resolveDataDir(*dataDirFlag)
	closeLog, err := setupLogging(dataDir)
	if err != nil {
		// Without logging there is nowhere sensible to report the failure, but
		// the window still opens and shows it.
		slog.Error("open log file", "err", err)
	} else {
		defer closeLog()
	}

	cfg := config.Defaults()
	cfg.Listen = chooseListenAddr(dataDir)
	cfg.DataDir = dataDir
	cfg.DBPath = filepath.Join(dataDir, "databak.db")
	cfg.LogLevel = "info"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	desktopSecret := randomDesktopSecret()
	if desktopSecret == "" {
		slog.Error("generate desktop session secret")
		os.Exit(1)
	}

	var inst *app.Instance
	var startErr error
	if err := cfg.Validate(); err != nil {
		startErr = err
	} else {
		inst, startErr = app.Start(ctx, &cfg, app.Options{
			Version:       version,
			Desktop:       true,
			DesktopSecret: desktopSecret,
			SessionTTL:    30 * 24 * time.Hour,
		})
	}
	if startErr != nil {
		slog.Error("desktop start", "err", startErr)
	}

	handler := bootstrapHandler(inst, startErr, dataDir, desktopSecret)

	err = wails.Run(&options.App{
		Title:            "燧岚运维台",
		Width:            1280,
		Height:           760,
		MinWidth:         1024,
		MinHeight:        640,
		MaxWidth:         1600,
		MaxHeight:        900,
		BackgroundColour: &options.RGBA{R: 244, G: 246, B: 250, A: 255},
		AssetServer:      &assetserver.Options{Handler: handler},
		OnShutdown: func(context.Context) {
			shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			if inst != nil {
				if err := inst.Shutdown(shutdownCtx); err != nil {
					slog.Warn("desktop shutdown", "err", err)
				}
			}
			cancel()
		},
	})
	if err != nil {
		slog.Error("wails run", "err", err)
		os.Exit(1)
	}

	// OnShutdown normally runs; call Shutdown again for the paths where the
	// window is destroyed without firing it. Shutdown is idempotent.
	shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	if inst != nil {
		_ = inst.Shutdown(shutdownCtx)
	}
	stop()
}

func randomDesktopSecret() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	return hex.EncodeToString(buf)
}

// resolveDataDir keeps desktop state out of the installation directory.
func resolveDataDir(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if v := os.Getenv("DATABAK_DATA_DIR"); v != "" {
		return v
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return "./data"
	}
	return filepath.Join(base, "FirenebOps", "data")
}

// chooseListenAddr keeps the WebView origin stable across launches.
//
// localStorage (including the login token) and cookies are scoped by origin,
// so a new random port on every launch would force a fresh login. The chosen
// port is saved in the data directory and reused. If another instance already
// holds it, a temporary port is used and the saved value is kept for the next
// normal launch.
func chooseListenAddr(dataDir string) string {
	portFile := filepath.Join(dataDir, "listen_port")
	if b, err := os.ReadFile(portFile); err == nil {
		if port, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && port >= 1024 && port <= 65535 {
			if loopbackPortFree(port) {
				return fmt.Sprintf("127.0.0.1:%d", port)
			}
			return randomLoopbackAddr()
		}
	}

	addr := randomLoopbackAddr()
	if host, port, err := net.SplitHostPort(addr); err == nil && host != "" {
		if err := os.MkdirAll(dataDir, 0o755); err == nil {
			_ = os.WriteFile(portFile, []byte(port), 0o600)
		}
	}
	return addr
}

func randomLoopbackAddr() string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "127.0.0.1:0"
	}
	defer ln.Close()
	return ln.Addr().String()
}

func loopbackPortFree(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// setupLogging mirrors logs to %APPDATA%\FirenebOps\data\logs. A GUI build has
// no console, so the file is the only way to diagnose startup problems.
func setupLogging(dataDir string) (func(), error) {
	logDir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(logDir, "fireneb-ops.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	logger := slog.New(slog.NewTextHandler(fanout{file: f, console: os.Stdout}, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)
	return func() { _ = f.Close() }, nil
}

// fanout writes to both sinks but never lets a broken console (a windowsgui
// build has no stdout) swallow the file log, which is what io.MultiWriter
// would do.
type fanout struct {
	file    io.Writer
	console io.Writer
}

func (f fanout) Write(p []byte) (int, error) {
	n, err := f.file.Write(p)
	if f.console != nil {
		_, _ = f.console.Write(p)
	}
	return n, err
}

// bootstrapHandler answers the WebView's initial request. On success it
// redirects to the local server origin, which is what makes the page a normal
// same-origin web app (cookies and WebSockets included). On startup failure it
// renders a diagnostic page instead of an empty window.
func bootstrapHandler(inst *app.Instance, startErr error, dataDir, desktopSecret string) http.Handler {
	if startErr != nil || inst == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = io.WriteString(w, errorPage(startErr, dataDir))
		})
	}

	target := strings.TrimRight(inst.URL, "/")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dest := target + r.URL.RequestURI()
		if r.URL.Path == "/" || r.URL.Path == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = io.WriteString(w, splashPage(dest, desktopSecret))
			return
		}
		http.Redirect(w, r, dest, http.StatusFound)
	})
}

func splashPage(dest, desktopSecret string) string {
	redirect := dest
	if desktopSecret != "" {
		redirect += "#desktop=" + desktopSecret
	}
	escaped := html.EscapeString(redirect)
	quoted, _ := json.Marshal(redirect)
	return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta http-equiv="refresh" content="0;url=` + escaped + `">
<title>燧岚运维台</title>
<style>
  html,body{height:100%;margin:0}
  body{display:grid;place-items:center;background:#f4f6fa;color:#0f172a;
       font:14px/1.6 "Microsoft YaHei","PingFang SC",system-ui,sans-serif}
  .wrap{display:flex;flex-direction:column;align-items:center;gap:14px}
  .logo{width:58px;height:58px;border-radius:16px;display:grid;place-items:center;
        background:linear-gradient(135deg,#2563eb,#2f6bd9);color:#fff;font-weight:800;
        font-size:20px;box-shadow:0 14px 34px rgba(79,140,255,.35)}
  .title{font-size:17px;font-weight:700;letter-spacing:-.01em}
  .hint{color:#64748b;font-size:13px}
  .bar{width:180px;height:3px;border-radius:3px;background:#dbe4f3;overflow:hidden}
  .bar i{display:block;width:40%;height:100%;border-radius:3px;background:#2563eb;
         animation:slide 1s ease-in-out infinite}
  @keyframes slide{0%{transform:translateX(-100%)}100%{transform:translateX(350%)}}
</style>
</head>
<body>
  <div class="wrap">
    <div class="logo">db</div>
    <div class="title">燧岚运维台</div>
    <div class="hint">正在启动本地服务…</div>
    <div class="bar"><i></i></div>
  </div>
  <script>location.replace(` + string(quoted) + `)</script>
</body>
</html>`
}

func errorPage(err error, dataDir string) string {
	msg := "未知错误"
	if err != nil {
		msg = err.Error()
	}
	logPath := filepath.Join(dataDir, "logs", "fireneb-ops.log")
	return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>启动失败 · 燧岚运维台</title>
<style>
  html,body{height:100%;margin:0}
  body{display:grid;place-items:center;background:#f4f6fa;color:#0f172a;
       font:14px/1.7 "Microsoft YaHei","PingFang SC",system-ui,sans-serif;padding:32px}
  .card{max-width:720px;background:#fff;border:1px solid #e2e8f0;border-radius:16px;
        padding:28px 30px;box-shadow:0 20px 50px rgba(15,23,42,.08)}
  h1{margin:0 0 6px;font-size:19px}
  p{color:#475569;margin:6px 0}
  pre{white-space:pre-wrap;word-break:break-word;background:#0f172a;color:#e2e8f0;
      padding:14px 16px;border-radius:10px;font-size:13px}
  code{background:#eef2f7;border-radius:5px;padding:1px 6px}
</style>
</head>
<body>
  <div class="card">
    <h1>本地服务启动失败</h1>
    <p>桌面版无法启动内置服务，请查看下面的错误与日志文件。</p>
    <pre>` + html.EscapeString(msg) + `</pre>
    <p>日志：<code>` + html.EscapeString(logPath) + `</code></p>
    <p>数据目录：<code>` + html.EscapeString(dataDir) + `</code></p>
  </div>
</body>
</html>`
}
