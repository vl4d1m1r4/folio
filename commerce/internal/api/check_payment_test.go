package api_test

import (
	"net/http"
	"strconv"
	"testing"

	"folio-commerce/internal/api"
	"folio-commerce/internal/payments"
)

// The buyer approves on the mock Halk page but the return never arrives:
// the admin's check with the bank pays the order.
func TestCheckPayment_MockApprovedWithoutReturn(t *testing.T) {
	e, st := payApp(t, "halk", payments.ModeMock, true, api.Config{})
	r := cardCheckout(t, e)
	fields := toValues(r.Payment.Fields)
	fields.Set("action", "approve")
	if sub := postForm(e, "/shop/pay/mock", fields, ""); sub.Code != 200 {
		t.Fatalf("approve: %d %s", sub.Code, sub.Body)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM orders WHERE paid_at IS NOT NULL`); n != 0 {
		t.Fatalf("paid before the check: %d", n)
	}
	id := strconv.Itoa(count(t, st, `SELECT id FROM orders`))
	rec := internal(t, e, http.MethodPost, "/internal/admin/orders/"+id+"/check-payment", nil)
	got := decodeBody(t, rec)
	atts, _ := got["attempts"].([]any)
	if rec.Code != 200 || got["paid_at"] == nil || len(atts) != 1 || atts[0].(map[string]any)["status"] != "success" {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
}

func TestCheckPayment_NotSupported(t *testing.T) {
	e, st := payApp(t, "cpay", payments.ModeMock, true, api.Config{})
	cardCheckout(t, e)
	id := strconv.Itoa(count(t, st, `SELECT id FROM orders`))
	rec := internal(t, e, http.MethodPost, "/internal/admin/orders/"+id+"/check-payment", nil)
	if rec.Code != http.StatusConflict || decodeBody(t, rec)["code"] != "not_supported" {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	if rec := internal(t, e, http.MethodPost, "/internal/admin/orders/999/check-payment", nil); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
}

func TestAdminPayments_StatusQueryFlag(t *testing.T) {
	e, _ := payApp(t, "halk", payments.ModeTest, false, api.Config{})
	if got := decodeBody(t, internal(t, e, http.MethodGet, "/internal/admin/payments", nil)); got["status_query"] != false {
		t.Fatalf("without api credentials: %v", got["status_query"])
	}
	body := map[string]any{"enabled": true, "window_minutes": 30,
		"settings": map[string]any{"provider": "halk", "mode": "test", "merchant_id": "m1", "merchant_name": "Shop"},
		"secret":   map[string]string{"api_username": "u", "api_password": "p"}}
	got := decodeBody(t, internal(t, e, http.MethodPut, "/internal/admin/payments", body))
	if got["status_query"] != true || got["ready"] != true {
		t.Fatalf("with api credentials: %v", got)
	}
}
