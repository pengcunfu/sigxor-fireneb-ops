package webapi

import (
	"net/http/httptest"
	"testing"
)

func TestParseUpdateName(t *testing.T) {
	cases := []struct {
		name    string
		version string
		os      string
		arch    string
		ok      bool
	}{
		{"fireneb-ops-agent-1.2.0-linux-amd64", "1.2.0", "linux", "amd64", true},
		{"fireneb-ops-agent-1.2.0-windows-amd64.exe", "1.2.0", "windows", "amd64", true},
		{"smon-agent-0.9.1-linux-arm64", "0.9.1", "linux", "arm64", true},
		{"agent-1.0.0-linux-amd64", "", "", "", false},
		{"fireneb-ops-agent-linux-amd64", "", "", "", false},
		{"fireneb-ops-agent-1.0.0-linux-amd64.zip", "", "", "", false},
	}
	for _, c := range cases {
		u, ok := parseUpdateName(c.name)
		if ok != c.ok {
			t.Fatalf("%s: ok = %v, want %v", c.name, ok, c.ok)
		}
		if !ok {
			continue
		}
		if u.Version != c.version || u.OS != c.os || u.Arch != c.arch {
			t.Fatalf("%s parsed as %+v", c.name, u)
		}
	}
}

func TestMapRemoteArch(t *testing.T) {
	for in, want := range map[string]string{
		"x86_64": "amd64", "amd64": "amd64",
		"aarch64": "arm64", "arm64": "arm64",
		"i686": "386", "ppc64le": "",
	} {
		if got := mapRemoteArch(in); got != want {
			t.Fatalf("mapRemoteArch(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeServerURL(t *testing.T) {
	r := httptest.NewRequest("POST", "http://127.0.0.1:8095/api/hosts/1/install-agent", nil)
	if got, err := normalizeServerURL("", r); err != nil || got != "http://127.0.0.1:8095" {
		t.Fatalf("default origin = %q, %v", got, err)
	}
	if got, err := normalizeServerURL("https://ops.example.com/", r); err != nil || got != "https://ops.example.com" {
		t.Fatalf("explicit url = %q, %v", got, err)
	}
	if _, err := normalizeServerURL("ftp://ops.example.com", r); err == nil {
		t.Fatal("ftp url must be rejected")
	}
	if _, err := normalizeServerURL("https://a\r\nb", r); err == nil {
		t.Fatal("newline must be rejected")
	}
}

func TestRequestOriginHonoursProxyHeaders(t *testing.T) {
	r := httptest.NewRequest("POST", "http://internal:8095/api/hosts/1/install-agent", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "ops.example.com")
	if got := requestOrigin(r); got != "https://ops.example.com" {
		t.Fatalf("requestOrigin = %q", got)
	}
}
