package api_test

import (
	"net/http"
	"strings"
	"testing"

	"folio-commerce/internal/payments"
)

func TestAdminPayments_NeverReturnsSecret(t *testing.T) {
	e, st := newTestApp(t)
	st.Cipher = payments.NewCipher("0123456789abcdef0123456789abcdef")
	body := map[string]any{"enabled": true, "window_minutes": 30,
		"settings": map[string]any{"provider": "cpay", "mode": "test", "merchant_id": "m", "merchant_name": "Shop"},
		"secret":   map[string]string{"checksum_key": "TOP-SECRET-VALUE"}}
	rec := internal(t, e, http.MethodPut, "/internal/admin/payments", body)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "TOP-SECRET-VALUE") {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	rec = internal(t, e, http.MethodGet, "/internal/admin/payments", nil)
	got := decodeBody(t, rec)
	if strings.Contains(rec.Body.String(), "TOP-SECRET-VALUE") || got["secret_set"] != true ||
		got["ready"] != true || got["enabled"] != true || got["mock_available"] != false {
		t.Fatalf("get: %s", rec.Body.String())
	}
	// A blank secret keeps the stored one.
	body["secret"] = map[string]string{"checksum_key": ""}
	internal(t, e, http.MethodPut, "/internal/admin/payments", body)
	if sec, err := st.CardSecret(t.Context(), "cpay", payments.ModeTest); err != nil || sec["checksum_key"] != "TOP-SECRET-VALUE" {
		t.Fatalf("secret = %v, %v", sec, err)
	}
}

func TestAdminPayments_RejectsMockWhenDisabled(t *testing.T) {
	e, st := newTestApp(t)
	st.Cipher = payments.NewCipher("0123456789abcdef0123456789abcdef")
	put := func(set map[string]any) int {
		return internal(t, e, http.MethodPut, "/internal/admin/payments",
			map[string]any{"enabled": true, "settings": set}).Code
	}
	if c := put(map[string]any{"provider": "cpay", "mode": "mock"}); c != 422 {
		t.Fatalf("mock: %d", c)
	}
	if c := put(map[string]any{"provider": "nope", "mode": "test"}); c != 422 {
		t.Fatalf("provider: %d", c)
	}
	if c := put(map[string]any{"provider": "cpay", "mode": "weird"}); c != 422 {
		t.Fatalf("mode: %d", c)
	}
	st.MockAllowed = true
	if c := put(map[string]any{"provider": "cpay", "mode": "mock"}); c != 200 {
		t.Fatalf("mock allowed: %d", c)
	}
}
