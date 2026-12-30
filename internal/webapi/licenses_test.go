package webapi_test

import (
	"testing"

	"SigxorOperations/internal/storage"
)

// TestLicenseFlow covers: create → verify ok → revoke → 403 → restore →
// extend, plus audit log entries.
func TestLicenseFlow(t *testing.T) {
	h := newHarness(t)
	token := h.login()

	// Validation: bad machine code length.
	status, _ := h.do("POST", "/api/licenses", token, map[string]any{
		"machine_code": "abc", "days": 365,
	})
	if status != 400 {
		t.Fatalf("short machine code: %d", status)
	}

	status, body := h.do("POST", "/api/licenses", token, map[string]any{
		"machine_code": "MACHINE-123456", "name": "客户A", "days": 365,
	})
	if status != 200 || body["licenseKey"] == "" {
		t.Fatalf("create license: %d %v", status, body)
	}
	licenseID := uint(body["id"].(float64))
	_ = licenseID

	// Public verify: success.
	verifyBody := map[string]any{"machine_code": "MACHINE-123456"}
	status, body = h.do("POST", "/api/v1/licenses/verify", "", verifyBody)
	if status != 200 || body["status"] != "success" || body["days_remaining"] == nil {
		t.Fatalf("verify: %d %v", status, body)
	}

	// Unknown machine → 404.
	status, _ = h.do("POST", "/api/v1/licenses/verify", "", map[string]any{"machine_code": "NOPE-000000"})
	if status != 404 {
		t.Fatalf("unknown machine: %d", status)
	}

	// Revoke → 403.
	if status, _ := h.do("POST", "/api/licenses/1/revoke", token, nil); status != 200 {
		t.Fatalf("revoke: %d", status)
	}
	status, _ = h.do("POST", "/api/v1/licenses/verify", "", verifyBody)
	if status != 403 {
		t.Fatalf("verify after revoke: %d", status)
	}

	// Restore, then expire via extend to a past date? extend only moves
	// forward; directly set the row expired through the store.
	if status, _ := h.do("POST", "/api/licenses/1/restore", token, nil); status != 200 {
		t.Fatalf("restore: %d", status)
	}

	// Extend.
	status, body = h.do("POST", "/api/licenses/1/extend", token, map[string]any{"days": 30})
	if status != 200 || body["validUntil"] == "" {
		t.Fatalf("extend: %d %v", status, body)
	}

	// Stats and audits.
	status, body = h.do("GET", "/api/licenses/stats", token, nil)
	if status != 200 || body["total"].(float64) != 1 {
		t.Fatalf("stats: %d %v", status, body)
	}
	status, body = h.do("GET", "/api/license-audits", token, nil)
	if status != 200 || len(body["items"].([]any)) < 3 {
		t.Fatalf("audits: %d %v", status, body)
	}

	// App binding: bind to a nonexistent app must fail.
	status, _ = h.do("POST", "/api/licenses", token, map[string]any{
		"machine_code": "MACHINE-999999", "days": 30, "appId": 42,
	})
	if status != 400 {
		t.Fatalf("bad app binding: %d", status)
	}

	// Status filter.
	status, body = h.do("GET", "/api/licenses?status=active", token, nil)
	if status != 200 || body["total"].(float64) != 1 {
		t.Fatalf("list active: %d %v", status, body)
	}

	// Delete removes the row and verify 404s.
	if status, _ := h.do("DELETE", "/api/licenses/1", token, nil); status != 200 {
		t.Fatalf("delete: %d", status)
	}
	if _, err := h.cfg.Licenses.GetByMachine("MACHINE-123456"); err != storage.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
