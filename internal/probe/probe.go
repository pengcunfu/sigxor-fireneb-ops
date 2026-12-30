// Package probe runs active HTTP/TCP health checks and heartbeat sweeps.
package probe

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"SigxorOperations/internal/storage"
)

// Outcome is the result of one check.
type Outcome struct {
	OK         bool
	StatusCode int
	LatencyMs  int
	Error      string
}

// Runner schedules and executes probes.
type Runner struct {
	Probes      *storage.ProbeStore
	Concurrency int
	Tick        time.Duration
	MaxBody     int64
	Log         *slog.Logger

	client *http.Client
}

// NewRunner builds a runner with sane defaults.
func NewRunner(probes *storage.ProbeStore, concurrency, tickSeconds int, log *slog.Logger) *Runner {
	if concurrency < 1 {
		concurrency = 8
	}
	if tickSeconds < 1 {
		tickSeconds = 5
	}
	r := &Runner{
		Probes:      probes,
		Concurrency: concurrency,
		Tick:        time.Duration(tickSeconds) * time.Second,
		MaxBody:     1 << 20,
		Log:         log,
	}
	r.client = &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DisableKeepAlives:     false,
			MaxIdleConns:          32,
			IdleConnTimeout:       60 * time.Second,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 0,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("stopped after 3 redirects")
			}
			if !safeScheme(req.URL) || blockedHost(req.URL.Hostname()) {
				return fmt.Errorf("redirect to disallowed target")
			}
			return nil
		},
	}
	return r
}

// Run ticks forever until ctx is cancelled. Due probes are marked before
// dispatch, so a slow check never causes a double schedule.
func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(r.Tick)
	defer ticker.Stop()
	var wg sync.WaitGroup
	sem := make(chan struct{}, r.Concurrency)

	dispatch := func() {
		now := time.Now().UTC()
		due, err := r.Probes.Due(now, 100)
		if err != nil {
			r.Log.Error("probe: load due", "err", err)
			return
		}
		for _, p := range due {
			interval := time.Duration(p.IntervalSec) * time.Second
			jitterCap := interval / 10
			if jitterCap > 30*time.Second {
				jitterCap = 30 * time.Second
			}
			var jitter time.Duration
			if jitterCap > 0 {
				jitter = time.Duration(rand.Int64N(int64(jitterCap)))
			}
			next := now.Add(interval + jitter)
			ok, err := r.Probes.AdvanceNextCheck(p.ID, p.NextCheckAt, next)
			if err != nil {
				r.Log.Error("probe: advance schedule", "probe", p.ID, "err", err)
				continue
			}
			if !ok {
				continue
			}
			wg.Add(1)
			go func(p storage.Probe) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					return
				}
				out := r.Check(ctx, &p)
				if _, _, err := r.Probes.RecordResult(p.ID, out.OK, out.StatusCode, out.LatencyMs, out.Error, time.Now().UTC()); err != nil {
					r.Log.Error("probe: record result", "probe", p.ID, "err", err)
				}
			}(p)
		}
	}

	dispatch()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-ticker.C:
			dispatch()
		}
	}
}

// Check executes one probe with its configured timeout.
func (r *Runner) Check(ctx context.Context, p *storage.Probe) Outcome {
	timeout := time.Duration(p.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	var out Outcome
	switch p.Kind {
	case storage.ProbeHTTP:
		out = r.checkHTTP(cctx, p)
	case storage.ProbeTCP:
		out = r.checkTCP(cctx, p)
	default:
		out.Error = "unsupported probe kind"
	}
	if out.StatusCode == 0 && out.Error == "" && !out.OK {
		out.Error = "check failed"
	}
	out.LatencyMs = int(time.Since(start).Milliseconds())
	if cctx.Err() == context.DeadlineExceeded {
		out.OK = false
		out.Error = "timeout"
	}
	return out
}

func (r *Runner) checkHTTP(ctx context.Context, p *storage.Probe) Outcome {
	u, err := url.Parse(p.Target)
	if err != nil || !safeScheme(u) || blockedHost(u.Hostname()) {
		return Outcome{Error: "invalid or disallowed URL"}
	}
	method := http.MethodGet
	if strings.EqualFold(p.Method, http.MethodHead) {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return Outcome{Error: truncate(err.Error())}
	}
	req.Header.Set("User-Agent", "sigxoroperations-probe/1")
	resp, err := r.client.Do(req)
	if err != nil {
		return Outcome{Error: truncate(err.Error())}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, r.MaxBody))

	ok := false
	if p.ExpectedStatus > 0 {
		ok = resp.StatusCode == p.ExpectedStatus
	} else {
		ok = resp.StatusCode >= 200 && resp.StatusCode < 400
	}
	if !ok {
		return Outcome{StatusCode: resp.StatusCode, Error: fmt.Sprintf("unexpected status %d", resp.StatusCode)}
	}
	return Outcome{OK: true, StatusCode: resp.StatusCode}
}

func (r *Runner) checkTCP(ctx context.Context, p *storage.Probe) Outcome {
	target := strings.TrimSpace(p.Target)
	if _, _, err := net.SplitHostPort(target); err != nil {
		return Outcome{Error: "target must be host:port"}
	}
	host, _, _ := net.SplitHostPort(target)
	if blockedHost(host) {
		return Outcome{Error: "disallowed target"}
	}
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "tcp", target)
	if err != nil {
		return Outcome{Error: truncate(err.Error())}
	}
	_ = conn.Close()
	return Outcome{OK: true}
}

func safeScheme(u *url.URL) bool {
	return u != nil && (u.Scheme == "http" || u.Scheme == "https")
}

// blockedHost refuses cloud metadata endpoints. Private networks stay allowed:
// probing internal services is the point of this tool.
func blockedHost(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return false
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

func truncate(s string) string {
	if len(s) > 500 {
		return s[:500]
	}
	return s
}

// ValidateTarget performs the same scheme/host checks used at runtime, so the
// API can reject bad probe targets when they are configured.
func ValidateTarget(kind, target string) error {
	switch kind {
	case storage.ProbeHTTP:
		u, err := url.Parse(strings.TrimSpace(target))
		if err != nil || !safeScheme(u) || u.Hostname() == "" {
			return fmt.Errorf("HTTP 探针需要合法的 http/https URL")
		}
		if blockedHost(u.Hostname()) {
			return fmt.Errorf("不允许探测云元数据地址")
		}
		return nil
	case storage.ProbeTCP:
		host, _, err := net.SplitHostPort(strings.TrimSpace(target))
		if err != nil || host == "" {
			return fmt.Errorf("TCP 探针需要 host:port")
		}
		if blockedHost(host) {
			return fmt.Errorf("不允许探测云元数据地址")
		}
		return nil
	default:
		return fmt.Errorf("探针类型必须是 http 或 tcp")
	}
}
