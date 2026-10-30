package webapi

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// In-memory rate limiting and login lockout, adapted from fireneb-auth's
// security.go. Single-process only, which matches the self-hosted deployment
// model (one binary, one SQLite).

type rateBucket struct {
	count   int
	resetAt time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket
	window  time.Duration
	max     int
}

func newRateLimiter(window time.Duration, max int) *rateLimiter {
	return &rateLimiter{
		buckets: make(map[string]*rateBucket),
		window:  window,
		max:     max,
	}
}

// allow counts one hit and reports whether the key may proceed; when blocked
// it returns the seconds to wait.
func (rl *rateLimiter) allow(key string) (bool, int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	b, ok := rl.buckets[key]
	if !ok || !b.resetAt.After(now) {
		b = &rateBucket{resetAt: now.Add(rl.window)}
		rl.buckets[key] = b
	}
	b.count++

	// Bound memory: drop expired buckets when the table grows large.
	if len(rl.buckets) > 5000 {
		for k, v := range rl.buckets {
			if !v.resetAt.After(now) {
				delete(rl.buckets, k)
			}
		}
	}

	if b.count > rl.max {
		return false, int(math.Ceil(b.resetAt.Sub(now).Seconds()))
	}
	return true, 0
}

type loginRecord struct {
	failures    int
	lockedUntil time.Time
	lastFailure time.Time
}

type loginGuard struct {
	mu          sync.Mutex
	records     map[string]*loginRecord
	maxFailures int
	lockFor     time.Duration
}

func newLoginGuard() *loginGuard {
	return &loginGuard{
		records:     make(map[string]*loginRecord),
		maxFailures: 5,
		lockFor:     15 * time.Minute,
	}
}

func loginKey(username, ip string) string { return username + "|" + ip }

// check reports whether the username+ip pair is currently locked out.
func (g *loginGuard) check(username, ip string) (bool, int) {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := loginKey(username, ip)
	rec := g.records[key]
	if rec == nil {
		return false, 0
	}
	if rec.lockedUntil.After(time.Now()) {
		return true, int(math.Ceil(time.Until(rec.lockedUntil).Seconds()))
	}
	// Only clean up once the lock has expired; while merely failing, the
	// counter must survive or the lock would never engage.
	if !rec.lockedUntil.IsZero() {
		delete(g.records, key)
	}
	return false, 0
}

func (g *loginGuard) recordFailure(username, ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := loginKey(username, ip)
	rec := g.records[key]
	if rec == nil {
		rec = &loginRecord{}
		g.records[key] = rec
	}
	now := time.Now()
	if !rec.lockedUntil.After(now) {
		rec.failures++
		rec.lastFailure = now
	}
	if rec.failures >= g.maxFailures {
		rec.failures = 0
		rec.lockedUntil = now.Add(g.lockFor)
	}

	if len(g.records) > 5000 {
		for k, v := range g.records {
			if v.lockedUntil.IsZero() && now.Sub(v.lastFailure) > g.lockFor {
				delete(g.records, k)
			}
		}
	}
}

// reset clears the failure record after a successful login.
func (g *loginGuard) reset(username, ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.records, loginKey(username, ip))
}

// limit wraps a handler with a per-IP rate limiter.
func (s *Server) limit(l *rateLimiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, retry := l.allow(clientIP(r)); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			writeError(w, http.StatusTooManyRequests, "请求过于频繁，请稍后再试")
			return
		}
		next(w, r)
	}
}
