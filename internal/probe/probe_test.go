package probe

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"SigxorOperations/internal/storage"
)

func TestHTTPCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	r := NewRunner(nil, 1, 1, slog.Default())
	ok := r.Check(context.Background(), &storage.Probe{Kind: storage.ProbeHTTP, Target: srv.URL, TimeoutMs: 2000})
	if !ok.OK || ok.StatusCode != 200 {
		t.Fatalf("healthy check = %+v", ok)
	}
	bad := r.Check(context.Background(), &storage.Probe{Kind: storage.ProbeHTTP, Target: srv.URL + "/fail", TimeoutMs: 2000})
	if bad.OK || bad.StatusCode != 500 || bad.Error == "" {
		t.Fatalf("failing check = %+v", bad)
	}
	exact := r.Check(context.Background(), &storage.Probe{
		Kind: storage.ProbeHTTP, Target: srv.URL + "/fail", TimeoutMs: 2000, ExpectedStatus: 500,
	})
	if !exact.OK {
		t.Fatalf("exact status check = %+v", exact)
	}
}

func TestTCPCheck(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	r := NewRunner(nil, 1, 1, slog.Default())
	out := r.Check(context.Background(), &storage.Probe{Kind: storage.ProbeTCP, Target: ln.Addr().String(), TimeoutMs: 2000})
	if !out.OK {
		t.Fatalf("tcp check = %+v", out)
	}
	closed := r.Check(context.Background(), &storage.Probe{Kind: storage.ProbeTCP, Target: "127.0.0.1:1", TimeoutMs: 500})
	if closed.OK {
		t.Fatalf("closed port should fail: %+v", closed)
	}
}

func TestValidateTarget(t *testing.T) {
	cases := []struct {
		kind, target string
		ok           bool
	}{
		{storage.ProbeHTTP, "https://example.com/health", true},
		{storage.ProbeHTTP, "file:///etc/passwd", false},
		{storage.ProbeHTTP, "http://169.254.169.254/latest/meta-data", false},
		{storage.ProbeTCP, "127.0.0.1:5432", true},
		{storage.ProbeTCP, "127.0.0.1", false},
		{"icmp", "127.0.0.1", false},
	}
	for _, c := range cases {
		err := ValidateTarget(c.kind, c.target)
		if (err == nil) != c.ok {
			t.Fatalf("ValidateTarget(%q,%q) err=%v, want ok=%v", c.kind, c.target, err, c.ok)
		}
	}
}
