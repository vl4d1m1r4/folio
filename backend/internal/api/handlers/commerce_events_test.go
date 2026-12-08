package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"folio/internal/commerce"
	"folio/internal/db"
	"folio/internal/models"
)

const eventsSecret = "test-secret-0123456789abcdef0123456789"

type sentEmail struct{ to, subject, body string }

// fakeSender records sends; fail decides per call whether to return an error.
type fakeSender struct {
	mu   sync.Mutex
	sent []sentEmail
	fail func(to, subject string) bool
}

func (f *fakeSender) SendEmail(_ context.Context, to, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil && f.fail(to, subject) {
		return errors.New("smtp down")
	}
	f.sent = append(f.sent, sentEmail{to, subject, body})
	return nil
}

func (f *fakeSender) subjects() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, s := range f.sent {
		out = append(out, s.to+"|"+s.subject)
	}
	return out
}

var eventsNow = time.Unix(1765000000, 0)

func newEventsTestHandler(t *testing.T) (*CommerceEventsHandler, *models.Repository, *sql.DB, *fakeSender) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	database.SetMaxOpenConns(1) // one in-memory database for every query
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	fs := &fakeSender{}
	h := NewCommerceEventsHandler(repo, fs, eventsSecret, "")
	h.now = func() time.Time { return eventsNow }
	return h, repo, database, fs
}

func orderJSON(lang, payment string) string {
	return fmt.Sprintf(`{"id":7,"number":1002,"token":"tok","status":"awaiting_fulfillment","lang":%q,
		"currency":"MKD","payment_method":%q,"created_at":"2026-12-08T10:00:00Z",
		"buyer":{"name":"Ana","email":"ana@example.com","phone":"070"},
		"address":{"line1":"Main 1","line2":"","city":"Skopje","postal_code":"1000","country":"MK"},
		"note":"","shipping_zone":"MK",
		"lines":[{"title":"Chair","sku":"CH-1","qty":2,"unit_price_minor":120000,"line_total_minor":240000,
			"vat_rate_bp":1800,"vat_minor":36610,"variant_id":3,"product_id":1}],
		"subtotal_minor":240000,"shipping_minor":0,"shipping_vat_minor":0,"vat_total_minor":36610,
		"total_minor":240000,"internal_note":"","paid_at":null}`, lang, payment)
}

func eventJSON(id, typ string, prev *string, order string) []byte {
	p := "null"
	if prev != nil {
		p = strconv.Quote(*prev)
	}
	return []byte(fmt.Sprintf(`{"id":%q,"type":%q,"created_at":"2026-12-08T10:00:00Z","previous_status":%s,"order":%s}`,
		id, typ, p, order))
}

func withStatus(order, status string) string {
	var m map[string]any
	_ = json.Unmarshal([]byte(order), &m)
	m["status"] = status
	b, _ := json.Marshal(m)
	return string(b)
}

// deliver posts body signed at ts (unix seconds) with the given secret.
func deliver(t *testing.T, h *CommerceEventsHandler, body []byte, ts int64, secret string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/internal/commerce/events", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Folio-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-Folio-Signature", commerce.Sign(secret, ts, body))
	rec := httptest.NewRecorder()
	if err := h.Receive(echo.New().NewContext(req, rec)); err != nil {
		t.Fatalf("handler error: %v", err)
	}
	return rec
}

func setOwner(t *testing.T, repo *models.Repository, owner string) {
	t.Helper()
	v := fmt.Sprintf(`{"catalog_enabled":true,"currency":"MKD","default_vat_rate_bp":1800,"owner_email":%q}`, owner)
	if err := repo.SetSetting(t.Context(), "shop", v); err != nil {
		t.Fatal(err)
	}
}

func eventStored(t *testing.T, database *sql.DB, id string) bool {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM commerce_events WHERE id = ?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func TestCommerceEvents_BadSignature(t *testing.T) {
	h, repo, database, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_bad", "order.created", nil, orderJSON("en", "cod"))
	rec := deliver(t, h, body, eventsNow.Unix(), "wrong-secret-0123456789abcdef0123456789")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if len(fs.subjects()) != 0 || eventStored(t, database, "evt_bad") {
		t.Fatalf("sent %v / stored despite bad signature", fs.subjects())
	}
	// Missing headers are rejected the same way.
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	_ = h.Receive(echo.New().NewContext(req, rec))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no headers: status = %d, want 401", rec.Code)
	}
}

func TestCommerceEvents_StaleTimestamp(t *testing.T) {
	h, repo, database, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_stale", "order.created", nil, orderJSON("en", "cod"))
	h.now = func() time.Time { return eventsNow.Add(301 * time.Second) }
	rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if len(fs.subjects()) != 0 || eventStored(t, database, "evt_stale") {
		t.Fatalf("sent %v / stored despite stale timestamp", fs.subjects())
	}
}

func TestCommerceEvents_Duplicate(t *testing.T) {
	h, repo, database, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_1", "order.created", nil, orderJSON("en", "cod"))

	rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret)
	if rec.Code != http.StatusOK {
		t.Fatalf("first: status = %d (%s)", rec.Code, rec.Body.String())
	}
	rec = deliver(t, h, body, eventsNow.Unix()+5, eventsSecret)
	if rec.Code != http.StatusOK {
		t.Fatalf("second: status = %d (%s)", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["duplicate"] != true {
		t.Errorf("second response = %s, want duplicate:true", rec.Body.String())
	}
	want := []string{"ana@example.com|Order #1002 confirmed", "owner@example.com|New order #1002"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	if !eventStored(t, database, "evt_1") {
		t.Fatal("event id not stored")
	}
}

func TestCommerceEvents_SendFailureRetries(t *testing.T) {
	h, repo, database, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_2", "order.created", nil, orderJSON("en", "cod"))

	fs.fail = func(string, string) bool { return true }
	rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if eventStored(t, database, "evt_2") {
		t.Fatal("id stored after a failed send")
	}

	fs.fail = nil
	rec = deliver(t, h, body, eventsNow.Unix()+60, eventsSecret)
	if rec.Code != http.StatusOK {
		t.Fatalf("redelivery: status = %d (%s)", rec.Code, rec.Body.String())
	}
	if got := fs.subjects(); len(got) != 2 {
		t.Fatalf("redelivery sent %v, want buyer + owner", got)
	}
	if !eventStored(t, database, "evt_2") {
		t.Fatal("id not stored after success")
	}
}

// When the buyer email went out but the owner email failed, the retry sends
// only the owner email.
func TestCommerceEvents_PartialFailureDoesNotResendBuyer(t *testing.T) {
	h, repo, _, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_3", "order.created", nil, orderJSON("en", "cod"))

	fs.fail = func(to, _ string) bool { return to == "owner@example.com" }
	if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	fs.fail = nil
	if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK {
		t.Fatalf("retry: status = %d", rec.Code)
	}
	want := []string{"ana@example.com|Order #1002 confirmed", "owner@example.com|New order #1002"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
}

func TestCommerceEvents_EmailLanguage(t *testing.T) {
	h, repo, _, fs := newEventsTestHandler(t)
	ui := `{"en":{"email_total":"Total"},"mk":{"email_order_confirmed_subject":"Нарачка #{number} е потврдена","email_owner_new_order_subject":""}}`
	if err := repo.SetSetting(t.Context(), "ui_strings", ui); err != nil {
		t.Fatal(err)
	}
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_mk", "order.created", nil, orderJSON("mk", "cod"))
	if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	want := []string{"ana@example.com|Нарачка #1002 е потврдена", "owner@example.com|New order #1002"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
}

func TestCommerceEvents_EmailsPerEvent(t *testing.T) {
	awaiting, shipped, cancelled := "awaiting_fulfillment", "shipped", "cancelled"
	cases := []struct {
		name, typ string
		prev      *string
		order     string
		want      []string
	}{
		{"created card", "order.created", nil, orderJSON("en", "card"), nil},
		{"paid", "order.paid", &awaiting, orderJSON("en", "card"),
			[]string{"ana@example.com|Order #1002 confirmed", "owner@example.com|New order #1002"}},
		{"shipped", "order.status_changed", &awaiting, withStatus(orderJSON("en", "cod"), shipped),
			[]string{"ana@example.com|Your order #1002 has shipped"}},
		{"status to cancelled", "order.status_changed", &awaiting, withStatus(orderJSON("en", "cod"), cancelled), nil},
		{"status to completed", "order.status_changed", &shipped, withStatus(orderJSON("en", "cod"), "completed"), nil},
		{"cancelled", "order.cancelled", &awaiting, withStatus(orderJSON("en", "cod"), cancelled),
			[]string{"ana@example.com|Order #1002 cancelled"}},
		{"unknown", "order.refunded", &shipped, withStatus(orderJSON("en", "cod"), "refunded"), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, repo, database, fs := newEventsTestHandler(t)
			setOwner(t, repo, "owner@example.com")
			rec := deliver(t, h, eventJSON("evt_x", c.typ, c.prev, c.order), eventsNow.Unix(), eventsSecret)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
			}
			if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("sent %v, want %v", got, c.want)
			}
			if !eventStored(t, database, "evt_x") {
				t.Fatal("event without email not acknowledged as stored")
			}
		})
	}
}

func TestCommerceEvents_OwnerFallback(t *testing.T) {
	body := eventJSON("evt_o", "order.created", nil, orderJSON("en", "cod"))

	// No owner_email: the site contact email.
	h, repo, _, fs := newEventsTestHandler(t)
	_ = repo.SetSetting(t.Context(), "site", `{"contactEmail":"contact@example.com"}`)
	deliver(t, h, body, eventsNow.Unix(), eventsSecret)
	if got := fs.subjects(); len(got) != 2 || got[1] != "contact@example.com|New order #1002" {
		t.Fatalf("site contact fallback: sent %v", got)
	}

	// Then the startup (env / config.yaml) contact email.
	h, _, _, fs = newEventsTestHandler(t)
	h.contactEmail = "config@example.com"
	deliver(t, h, body, eventsNow.Unix(), eventsSecret)
	if got := fs.subjects(); len(got) != 2 || got[1] != "config@example.com|New order #1002" {
		t.Fatalf("config fallback: sent %v", got)
	}

	// Neither: buyer email only.
	h, _, _, fs = newEventsTestHandler(t)
	deliver(t, h, body, eventsNow.Unix(), eventsSecret)
	if got := fs.subjects(); len(got) != 1 {
		t.Fatalf("no owner address: sent %v", got)
	}
}

func TestCommerceEvents_BadPayload(t *testing.T) {
	h, _, _, fs := newEventsTestHandler(t)
	for _, body := range []string{`not json`, `{"type":"order.created"}`} {
		rec := deliver(t, h, []byte(body), eventsNow.Unix(), eventsSecret)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, rec.Code)
		}
	}
	if len(fs.subjects()) != 0 {
		t.Fatal("sent mail for a bad payload")
	}
}
