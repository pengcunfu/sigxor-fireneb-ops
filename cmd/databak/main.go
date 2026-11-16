// Command databak runs the self-hosted backup and health-monitoring platform:
// admin UI, open API, probe scheduler, heartbeat sweeper and retention cleaner.
//
// The desktop build (cmd/desktop, Wails) starts the same app package; this
// command keeps the server / systemd deployment path working unchanged.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"databak/internal/app"
	"databak/internal/config"
)

// version is stamped at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	configPath := flag.String("config", "", "path to YAML config file")
	resetAdmin := flag.Bool("reset-admin", false, "reset the bootstrap admin account from config and exit")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fatal("config", err)
	}
	setLogLevel(cfg.LogLevel)

	if *resetAdmin {
		if err := app.ResetAdmin(cfg); err != nil {
			fatal("reset admin", err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	inst, err := app.Start(ctx, cfg, app.Options{Version: version})
	if err != nil {
		fatal("start", err)
	}

	exit := 0
	select {
	case <-ctx.Done():
		slog.Info("shutting down")
	case err := <-inst.ServeErr():
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server", "err", err)
			exit = 1
		}
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := inst.Shutdown(shutdownCtx); err != nil {
		slog.Warn("shutdown", "err", err)
	}
	cancel()
	if exit != 0 {
		os.Exit(exit)
	}
}

// panelURL kept for the existing main_test; the implementation lives in app.
func panelURL(addr string) string { return app.PanelURL(addr) }

func setLogLevel(level string) {
	var l slog.Level
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	slog.SetLogLoggerLevel(l)
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: l})))
}

func fatal(what string, err error) {
	slog.Error(what, "err", err)
	fmt.Fprintln(os.Stderr, "fatal:", what+":", err)
	os.Exit(1)
}
