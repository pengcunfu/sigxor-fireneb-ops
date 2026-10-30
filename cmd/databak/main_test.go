package main

import "testing"

func TestPanelURL(t *testing.T) {
	cases := map[string]string{
		":8095":           "http://localhost:8095",
		"0.0.0.0:8095":    "http://localhost:8095",
		"[::]:8095":       "http://localhost:8095",
		"127.0.0.1:8095":  "http://127.0.0.1:8095",
		"bak.example.com": "http://bak.example.com",
		"[::1]:9000":      "http://[::1]:9000",
	}
	for in, want := range cases {
		if got := panelURL(in); got != want {
			t.Errorf("panelURL(%q) = %q, want %q", in, got, want)
		}
	}
}
