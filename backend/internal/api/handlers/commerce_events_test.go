package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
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

// fakeSender records sends; fail decides per call whether to return an
// error. With block set, each send first signals entered and then waits for
// block to be closed.
type fakeSender struct {
	mu      sync.Mutex
	sent    []sentEmail
	fail    func(to, subject string) bool
	block   chan struct{}
	entered chan struct{}
}

func (f *fakeSender) SendEmail(_ context.Context, to, subject, body string) error {
	if f.block != nil {
		f.entered <- struct{}{}
		<-f.block
	}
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
	h := NewCommerceEventsHandler(repo, fs, eventsSecret, "", nil)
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
	want := []string{"owner@example.com|New order #1002", "ana@example.com|Order #1002 confirmed"}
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

// When the owner email went out but the buyer email failed, the retry sends
// only the buyer email.
func TestCommerceEvents_PartialFailureDoesNotResendOwner(t *testing.T) {
	h, repo, database, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_3", "order.created", nil, orderJSON("en", "cod"))

	fs.fail = func(to, _ string) bool { return to == "ana@example.com" }
	if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if eventStored(t, database, "evt_3") {
		t.Fatal("event recorded although the buyer email failed")
	}
	fs.fail = nil
	if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK {
		t.Fatalf("retry: status = %d", rec.Code)
	}
	want := []string{"owner@example.com|New order #1002", "ana@example.com|Order #1002 confirmed"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM commerce_event_emails`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("per-email records left behind: %d (%v)", n, err)
	}
}

// A buyer address the provider always rejects never holds back the owner's
// notification: the owner is notified on the first delivery and exactly once
// over all retries, and the event stays unrecorded (non-2xx) so commerce
// keeps retrying only the buyer email.
func TestCommerceEvents_RejectedBuyerStillNotifiesOwnerOnce(t *testing.T) {
	h, repo, database, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_bad", "order.created", nil, orderJSON("en", "cod"))
	fs.fail = func(to, _ string) bool { return to == "ana@example.com" }

	for i := 0; i < 3; i++ {
		rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret)
		if rec.Code < 300 {
			t.Fatalf("delivery %d: status = %d, want non-2xx", i, rec.Code)
		}
	}
	want := []string{"owner@example.com|New order #1002"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	if eventStored(t, database, "evt_bad") {
		t.Fatal("event recorded although the buyer email never went out")
	}
}

// A failed owner email doesn't stop the buyer's confirmation.
func TestCommerceEvents_FailedOwnerStillSendsBuyer(t *testing.T) {
	h, repo, database, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_own", "order.created", nil, orderJSON("en", "cod"))
	fs.fail = func(to, _ string) bool { return to == "owner@example.com" }

	if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	want := []string{"ana@example.com|Order #1002 confirmed"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	if eventStored(t, database, "evt_own") {
		t.Fatal("event recorded although the owner email failed")
	}
}

// Buyer emails use the order's language; the owner's notification uses the
// shop's default language.
func TestCommerceEvents_EmailLanguage(t *testing.T) {
	ui := `{"en":{"email_total":"Total"},"mk":{"email_order_confirmed_subject":"Нарачка #{number} е потврдена",` +
		`"email_owner_new_order_subject":"Нова нарачка #{number}","email_items":""}}`
	cases := []struct {
		name, langs, orderLang string
		want                   []string
	}{
		{"mk buyer, en shop", `[{"code":"en","default":true},{"code":"mk"}]`, "mk",
			[]string{"owner@example.com|New order #1002", "ana@example.com|Нарачка #1002 е потврдена"}},
		{"en buyer, mk shop", `[{"code":"en"},{"code":"mk","default":true}]`, "en",
			[]string{"owner@example.com|Нова нарачка #1002", "ana@example.com|Order #1002 confirmed"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, repo, _, fs := newEventsTestHandler(t)
			if err := repo.SetSetting(t.Context(), "ui_strings", ui); err != nil {
				t.Fatal(err)
			}
			if err := repo.SetSetting(t.Context(), "languages", c.langs); err != nil {
				t.Fatal(err)
			}
			setOwner(t, repo, "owner@example.com")
			body := eventJSON("evt_lang", "order.created", nil, orderJSON(c.orderLang, "cod"))
			if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK {
				t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
			}
			if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("sent %v, want %v", got, c.want)
			}
		})
	}
}

// A redelivery that arrives while the first delivery of the same id is still
// sending gets 409 (commerce retries later); once the first one finished, a
// redelivery is a duplicate.
func TestCommerceEvents_ConcurrentDeliveryInProgress(t *testing.T) {
	h, repo, database, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	fs.block, fs.entered = make(chan struct{}), make(chan struct{})
	body := eventJSON("evt_c", "order.created", nil, orderJSON("en", "cod"))

	first := make(chan int)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
		ts := eventsNow.Unix()
		req.Header.Set("X-Folio-Timestamp", strconv.FormatInt(ts, 10))
		req.Header.Set("X-Folio-Signature", commerce.Sign(eventsSecret, ts, body))
		rec := httptest.NewRecorder()
		_ = h.Receive(echo.New().NewContext(req, rec))
		first <- rec.Code
	}()
	<-fs.entered // the first delivery is inside its buyer send

	rec := deliver(t, h, body, eventsNow.Unix()+10, eventsSecret)
	if rec.Code != http.StatusConflict || errMsg(t, rec) != "in progress" {
		t.Fatalf("concurrent delivery: status = %d (%s), want 409 in progress", rec.Code, rec.Body.String())
	}
	if eventStored(t, database, "evt_c") {
		t.Fatal("id recorded before the emails went out")
	}

	go func() { <-fs.entered }() // let the owner send through as well
	close(fs.block)
	if code := <-first; code != http.StatusOK {
		t.Fatalf("first delivery: status = %d", code)
	}
	fs.block = nil

	rec = deliver(t, h, body, eventsNow.Unix()+20, eventsSecret)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"duplicate":true`)) {
		t.Fatalf("after completion: %d %s, want 200 duplicate", rec.Code, rec.Body.String())
	}
	if got := fs.subjects(); len(got) != 2 {
		t.Fatalf("sent %v, want buyer + owner once", got)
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
		{"created card", "order.created", nil, orderJSON("en", "card"), []string{"owner@example.com|New order #1002", "ana@example.com|Order #1002 confirmed"}},
		{"paid card", "order.paid", &awaiting, orderJSON("en", "card"), nil},
		{"created card booking", "order.created", nil,
			strings.Replace(bookingOrderJSON("en"), `"bank_transfer"`, `"card"`, 1),
			[]string{"owner@example.com|New order #1003", "ana@example.com|Booking #1003 confirmed"}},
		{"paid cod", "order.paid", &awaiting, orderJSON("en", "cod"), nil},
		{"paid bank transfer", "order.paid", &awaiting, orderJSON("en", "bank_transfer"),
			[]string{"ana@example.com|Order #1002 confirmed"}},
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
	if got := fs.subjects(); len(got) != 2 || got[0] != "contact@example.com|New order #1002" {
		t.Fatalf("site contact fallback: sent %v", got)
	}

	// Then the startup (env / config.yaml) contact email.
	h, _, _, fs = newEventsTestHandler(t)
	h.contactEmail = "config@example.com"
	deliver(t, h, body, eventsNow.Unix(), eventsSecret)
	if got := fs.subjects(); len(got) != 2 || got[0] != "config@example.com|New order #1002" {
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

type deadlineSender struct{ left []time.Duration }

func (d *deadlineSender) SendEmail(ctx context.Context, _, _, _ string) error {
	dl, ok := ctx.Deadline()
	if !ok {
		d.left = append(d.left, -1)
		return nil
	}
	d.left = append(d.left, time.Until(dl))
	return nil
}

// Sends run under a deadline below commerce's 10 s client timeout.
func TestCommerceEvents_SendsHaveDeadline(t *testing.T) {
	h, repo, _, _ := newEventsTestHandler(t)
	ds := &deadlineSender{}
	h.email = ds
	setOwner(t, repo, "owner@example.com")
	deliver(t, h, eventJSON("evt_d", "order.created", nil, orderJSON("en", "cod")), eventsNow.Unix(), eventsSecret)
	if len(ds.left) != 2 {
		t.Fatalf("sends = %d, want 2", len(ds.left))
	}
	for _, l := range ds.left {
		if l <= 0 || l > 9*time.Second {
			t.Fatalf("send deadline in %v, want (0, 9s]", l)
		}
	}
}

// expiringSender reports success only once the send deadline has passed, as
// a provider that accepts the message at the last moment.
type expiringSender struct{ n int }

func (e *expiringSender) SendEmail(ctx context.Context, _, _, _ string) error {
	<-ctx.Done()
	e.n++
	return nil
}

// A send that uses up the whole budget is still recorded, so redeliveries
// never send it again: each email goes out exactly once in all.
func TestCommerceEvents_RecordsAfterSendBudgetSpent(t *testing.T) {
	old := eventSendTimeout
	eventSendTimeout = 50 * time.Millisecond
	t.Cleanup(func() { eventSendTimeout = old })

	h, repo, _, _ := newEventsTestHandler(t)
	es := &expiringSender{}
	h.email = es
	setOwner(t, repo, "owner@example.com")
	body := eventJSON("evt_late", "order.created", nil, orderJSON("en", "cod"))
	ok := false
	for i := 0; i < 3 && !ok; i++ {
		rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret)
		ok = rec.Code == http.StatusOK
	}
	if !ok {
		t.Fatal("event never handled in 3 deliveries")
	}
	if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "duplicate") {
		t.Fatalf("redelivery = %d %s, want 200 duplicate", rec.Code, rec.Body.String())
	}
	if es.n != 2 {
		t.Fatalf("sends = %d, want 2 (buyer and owner, once each)", es.n)
	}
}

// bookingOrderJSON is a bank-transfer order with one booking line.
func bookingOrderJSON(lang string) string {
	return fmt.Sprintf(`{"id":8,"number":1003,"token":"tok2","status":"awaiting_fulfillment","lang":%q,
		"currency":"MKD","payment_method":"bank_transfer","created_at":"2026-12-08T10:00:00Z",
		"buyer":{"name":"Ana","email":"ana@example.com","phone":"070"},
		"address":{"line1":"","line2":"","city":"","postal_code":"","country":""},
		"note":"","shipping_zone":"",
		"lines":[{"title":"Therapy","sku":"TH-1","qty":1,"unit_price_minor":150000,"line_total_minor":150000,
			"vat_rate_bp":1800,"vat_minor":22881,"variant_id":4,"product_id":2,
			"appointment":{"id":9,"calendar_id":5,"start_utc":"2026-12-15T12:30:00Z","end_utc":"2026-12-15T13:00:00Z",
				"calendar_tz":"Europe/Skopje","buyer_tz":"Europe/Skopje","duration_min":30,"base_minor":120000,
				"fee_minor":30000,"status":"pending","pay_by":"2026-12-10T10:00:00Z","needs_review":""}}],
		"subtotal_minor":150000,"shipping_minor":0,"shipping_vat_minor":0,"vat_total_minor":22881,
		"total_minor":150000,"internal_note":"","paid_at":null,"payment_review":false,"needs_shipping":false}`, lang)
}

func eventReasonJSON(id, typ, prev, reason, order string) []byte {
	return []byte(fmt.Sprintf(`{"id":%q,"type":%q,"created_at":"2026-12-08T10:00:00Z","previous_status":%q,"reason":%q,"order":%s}`,
		id, typ, prev, reason, order))
}

func addStaff(t *testing.T, repo *models.Repository, calendarID int64, names map[string]string) {
	t.Helper()
	s := models.Staff{CalendarID: calendarID, Active: true}
	for lang, name := range names {
		s.Translations = append(s.Translations, models.StaffTranslation{LangCode: lang, Name: name})
	}
	if _, err := repo.CreateStaff(t.Context(), s); err != nil {
		t.Fatal(err)
	}
}

func TestCommerceEvents_BankTransferCreatedSendsReceived(t *testing.T) {
	h, repo, _, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	ui := `{"en":{"checkout_bank_transfer_instructions":"Pay to IBAN MK07 300"}}`
	if err := repo.SetSetting(t.Context(), "ui_strings", ui); err != nil {
		t.Fatal(err)
	}
	addStaff(t, repo, 5, map[string]string{"en": "Therapist A"})
	rec := deliver(t, h, eventJSON("evt_bt", "order.created", nil, bookingOrderJSON("en")), eventsNow.Unix(), eventsSecret)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	want := []string{"owner@example.com|New order #1003", "ana@example.com|Order #1003 received"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	buyer := html.UnescapeString(fs.sent[1].body)
	for _, part := range []string{"Pay to IBAN MK07 300", "reserved until 10.12.2026 11:00 (Europe/Skopje)", "15.12.2026", "13:30–14:00", "with Therapist A"} {
		if !strings.Contains(buyer, part) {
			t.Errorf("buyer email lacks %q:\n%s", part, buyer)
		}
	}
	owner := html.UnescapeString(fs.sent[0].body)
	for _, part := range []string{"Payment: bank transfer", "ana@example.com", "with Therapist A"} {
		if !strings.Contains(owner, part) {
			t.Errorf("owner email lacks %q:\n%s", part, owner)
		}
	}
}

func TestCommerceEvents_PaidSendsConfirmedOnce(t *testing.T) {
	h, repo, _, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	if err := repo.SetSetting(t.Context(), "languages", `[{"code":"en","default":true},{"code":"mk"}]`); err != nil {
		t.Fatal(err)
	}
	// mk has a blank name: the default language (en) is used.
	addStaff(t, repo, 5, map[string]string{"en": "Therapist A", "mk": ""})
	body := eventJSON("evt_paid", "order.paid", nil, bookingOrderJSON("mk"))
	for i := 0; i < 2; i++ {
		if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK {
			t.Fatalf("delivery %d: status = %d (%s)", i, rec.Code, rec.Body.String())
		}
	}
	want := []string{"ana@example.com|Booking #1003 confirmed"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	if !strings.Contains(fs.sent[0].body, "with Therapist A") {
		t.Errorf("name fallback missing:\n%s", fs.sent[0].body)
	}
}

func TestCommerceEvents_StaffNameInEmailLanguage(t *testing.T) {
	h, repo, _, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	if err := repo.SetSetting(t.Context(), "languages", `[{"code":"en","default":true},{"code":"mk"}]`); err != nil {
		t.Fatal(err)
	}
	addStaff(t, repo, 5, map[string]string{"en": "Therapist A", "mk": "Терапевт А"})
	deliver(t, h, eventJSON("evt_mk", "order.created", nil, bookingOrderJSON("mk")), eventsNow.Unix(), eventsSecret)
	if len(fs.sent) != 2 {
		t.Fatalf("sent %v", fs.subjects())
	}
	if !strings.Contains(fs.sent[0].body, "with Therapist A") {
		t.Errorf("owner (en) name:\n%s", fs.sent[0].body)
	}
	if !strings.Contains(fs.sent[1].body, "with Терапевт А") {
		t.Errorf("buyer (mk) name:\n%s", fs.sent[1].body)
	}
}

func TestCommerceEvents_UnpaidCancellation(t *testing.T) {
	h, repo, _, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	order := withStatus(bookingOrderJSON("en"), "cancelled")
	for _, ev := range [][]byte{
		eventReasonJSON("evt_s", "order.status_changed", "awaiting_fulfillment", "unpaid", order),
		eventReasonJSON("evt_u", "order.cancelled", "awaiting_fulfillment", "unpaid", order),
		eventReasonJSON("evt_m", "order.cancelled", "awaiting_fulfillment", "", order),
	} {
		if rec := deliver(t, h, ev, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK {
			t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
		}
	}
	want := []string{"ana@example.com|Order #1003 cancelled — not paid", "ana@example.com|Order #1003 cancelled"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	if !strings.Contains(fs.sent[0].body, "We did not receive payment in time") {
		t.Errorf("unpaid intro missing:\n%s", fs.sent[0].body)
	}
}

func TestCommerceEvents_PaymentReviewOwnerOnly(t *testing.T) {
	h, repo, _, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	order := withStatus(bookingOrderJSON("mk"), "cancelled")
	rec := deliver(t, h, eventReasonJSON("evt_r", "order.payment_review", "cancelled", "", order), eventsNow.Unix(), eventsSecret)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	want := []string{"owner@example.com|Late payment on cancelled order #1003"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
}

// appointmentEventJSON is an appointment.* event for the booking order, its
// appointment at start (Skopje 30 min) with the given status.
func appointmentEventJSON(id, typ, start, end, status string) []byte {
	appt := fmt.Sprintf(`{"id":9,"calendar_id":5,"start_utc":%q,"end_utc":%q,"calendar_tz":"Europe/Skopje",
		"buyer_tz":"Europe/Skopje","duration_min":30,"base_minor":120000,"fee_minor":30000,"status":%q,
		"pay_by":"2026-12-10T10:00:00Z","needs_review":""}`, start, end, status)
	return []byte(fmt.Sprintf(`{"id":%q,"type":%q,"created_at":"2026-12-08T10:00:00Z","previous_status":null,
		"order":%s,"appointment":%s}`, id, typ, bookingOrderJSON("en"), appt))
}

func TestCommerceEvents_AppointmentMoved(t *testing.T) {
	h, repo, _, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	addStaff(t, repo, 5, map[string]string{"en": "Therapist A"})
	body := appointmentEventJSON("evt_mv", "appointment.moved", "2026-12-16T16:00:00Z", "2026-12-16T16:30:00Z", "pending")
	for i := 0; i < 2; i++ {
		if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK {
			t.Fatalf("delivery %d: status = %d (%s)", i, rec.Code, rec.Body.String())
		}
	}
	want := []string{"ana@example.com|Your appointment has moved"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	b := html.UnescapeString(fs.sent[0].body)
	for _, part := range []string{"Your appointment has moved", "Therapy", "16.12.2026", "17:00–17:30", "Europe/Skopje", "with Therapist A"} {
		if !strings.Contains(b, part) {
			t.Errorf("moved email lacks %q:\n%s", part, b)
		}
	}
	// The order's old time (on its line) is not shown.
	if strings.Contains(b, "15.12.2026") {
		t.Errorf("moved email shows the old time:\n%s", b)
	}
}

func TestCommerceEvents_AppointmentCancelled(t *testing.T) {
	h, repo, _, fs := newEventsTestHandler(t)
	setOwner(t, repo, "owner@example.com")
	ui := `{"mk":{"email_appointment_cancelled_subject":"Терминот е откажан"}}`
	if err := repo.SetSetting(t.Context(), "ui_strings", ui); err != nil {
		t.Fatal(err)
	}
	body := appointmentEventJSON("evt_cx", "appointment.cancelled", "2026-12-15T12:30:00Z", "2026-12-15T13:00:00Z", "cancelled")
	body = []byte(strings.Replace(string(body), `"lang":"en"`, `"lang":"mk"`, 1))
	if rec := deliver(t, h, body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	want := []string{"ana@example.com|Терминот е откажан"}
	if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	b := html.UnescapeString(fs.sent[0].body)
	for _, part := range []string{"Терминот е откажан", "15.12.2026", "13:30–14:00"} {
		if !strings.Contains(b, part) {
			t.Errorf("cancelled email lacks %q:\n%s", part, b)
		}
	}
	// Without the appointment there is nothing to tell.
	noAppt := eventJSON("evt_cx2", "appointment.cancelled", nil, bookingOrderJSON("en"))
	if rec := deliver(t, h, noAppt, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK || len(fs.sent) != 1 {
		t.Fatalf("no appointment: %d, sent %v", rec.Code, fs.subjects())
	}
}

func TestCommerceEvents_CardEmails(t *testing.T) {
	cases := []struct {
		name string
		body []byte
		want []string
	}{
		{"created", eventJSON("evt_c", "order.created", nil, orderJSON("en", "card")),
			[]string{"owner@example.com|New order #1002", "ana@example.com|Order #1002 confirmed"}},
		{"paid", eventReasonJSON("evt_p", "order.paid", "awaiting_fulfillment", "", orderJSON("en", "card")), nil},
		{"replaced", eventReasonJSON("evt_r", "order.cancelled", "awaiting_fulfillment", "replaced", withStatus(orderJSON("en", "card"), "cancelled")), nil},
		{"card unpaid", eventReasonJSON("evt_u", "order.cancelled", "awaiting_fulfillment", "unpaid", withStatus(orderJSON("en", "card"), "cancelled")), nil},
		{"bank transfer unpaid", eventReasonJSON("evt_b", "order.cancelled", "awaiting_fulfillment", "unpaid", withStatus(orderJSON("en", "bank_transfer"), "cancelled")),
			[]string{"ana@example.com|Order #1002 cancelled — not paid"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, repo, _, fs := newEventsTestHandler(t)
			setOwner(t, repo, "owner@example.com")
			if rec := deliver(t, h, c.body, eventsNow.Unix(), eventsSecret); rec.Code != http.StatusOK {
				t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
			}
			if got := fs.subjects(); fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("sent %v, want %v", got, c.want)
			}
		})
	}
}
