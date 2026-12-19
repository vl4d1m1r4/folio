package outbox_test

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"folio-commerce/internal/db"
	"folio-commerce/internal/outbox"
	"folio-commerce/internal/store"
)

const secret = "test-secret-0123456789abcdef0123456789"

var start = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

// newStoreWithOrder places one order, which enqueues an order.created row.
func newStoreWithOrder(t *testing.T) *store.Store {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := store.New(d)
	ctx := context.Background()
	pub := "2026-01-01T00:00:00Z"
	if err := st.PutProduct(ctx, store.CatalogProduct{ProductID: 1, Variants: []store.CatalogVariant{
		{VariantID: 10, SKU: "A", Titles: map[string]string{"en": "A"}, PriceMinor: 1000, VATRateBP: 1800,
			Enabled: true, PublishedAt: &pub}}}); err != nil {
		t.Fatal(err)
	}
	cart, _, err := st.AddToNewCart(ctx, 10, 1, start)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PlaceOrder(ctx, cart, store.CheckoutInput{Lang: "en",
		Buyer:   store.Buyer{Name: "Ana", Email: "ana@example.com", Phone: "1"},
		Address: store.Address{Line1: "x", City: "x", PostalCode: "1", Country: "MK"}, PaymentMethod: "cod",
		ExpectedTotalMinor: 1000, Now: start}); err != nil {
		t.Fatal(err)
	}
	return st
}

type outboxRow struct {
	Attempts  int
	Next      string
	Delivered sql.NullString
	LastError string
	Payload   string
}

func readRow(t *testing.T, st *store.Store) outboxRow {
	t.Helper()
	var r outboxRow
	if err := st.DB.QueryRow(`SELECT attempts, next_attempt_at, delivered_at, last_error, payload FROM outbox`).
		Scan(&r.Attempts, &r.Next, &r.Delivered, &r.LastError, &r.Payload); err != nil {
		t.Fatal(err)
	}
	return r
}

type received struct {
	path, ts, sig, ctype string
	body                 []byte
}

// receiver answers with the next status in codes (200 once they run out).
func receiver(t *testing.T, codes ...int) (*httptest.Server, func() []received) {
	var mu sync.Mutex
	var got []received
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, received{r.URL.Path, r.Header.Get("X-Folio-Timestamp"), r.Header.Get("X-Folio-Signature"),
			r.Header.Get("Content-Type"), body})
		code := 200
		if len(got) <= len(codes) {
			code = codes[len(got)-1]
		}
		mu.Unlock()
		w.WriteHeader(code)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []received {
		mu.Lock()
		defer mu.Unlock()
		return append([]received(nil), got...)
	}
}

func TestWorker_DeliversAndRetries(t *testing.T) {
	st := newStoreWithOrder(t)
	srv, got := receiver(t, http.StatusInternalServerError)
	now := start
	w := &outbox.Worker{Store: st, URL: srv.URL + "/", Secret: secret, HTTP: srv.Client(),
		Now: func() time.Time { return now }}
	ctx := context.Background()

	w.RunOnce(ctx)
	r := readRow(t, st)
	if len(got()) != 1 || r.Attempts != 1 || r.Next != "2026-12-08T12:02:00Z" || r.Delivered.Valid ||
		r.LastError != "HTTP 500" {
		t.Fatalf("after failure: %d requests, %+v", len(got()), r)
	}

	// Not due yet: nothing is sent.
	now = start.Add(time.Minute)
	w.RunOnce(ctx)
	if len(got()) != 1 {
		t.Fatalf("sent before next_attempt_at")
	}

	now = start.Add(2 * time.Minute)
	w.RunOnce(ctx)
	r = readRow(t, st)
	reqs := got()
	if len(reqs) != 2 || !r.Delivered.Valid || r.Delivered.String != "2026-12-08T12:02:00Z" || r.Attempts != 1 {
		t.Fatalf("after success: %d requests, %+v", len(reqs), r)
	}
	last := reqs[1]
	if last.path != "/api/v1/internal/commerce/events" || last.ctype != "application/json" ||
		last.ts != strconv.FormatInt(now.Unix(), 10) || string(last.body) != r.Payload {
		t.Fatalf("request %+v", last)
	}
	if last.sig != outbox.Sign(secret, now.Unix(), last.body) {
		t.Fatalf("signature %s does not verify", last.sig)
	}
	if reqs[0].sig != outbox.Sign(secret, start.Unix(), reqs[0].body) {
		t.Fatalf("first signature does not verify")
	}

	// Delivered rows are never sent again.
	now = start.Add(time.Hour)
	w.RunOnce(ctx)
	if len(got()) != 2 {
		t.Fatalf("delivered row resent")
	}
}

func TestWorker_BackoffCapsAndGivesUp(t *testing.T) {
	st := newStoreWithOrder(t)
	srv, got := receiver(t, 404, 404, 404, 404)
	now := start
	w := &outbox.Worker{Store: st, URL: srv.URL, Secret: secret, HTTP: srv.Client(),
		Now: func() time.Time { return now }}
	ctx := context.Background()

	// The 6th attempt would wait 2^6 = 64 minutes; it is capped at 60.
	st.DB.Exec(`UPDATE outbox SET attempts = 5`)
	w.RunOnce(ctx)
	if r := readRow(t, st); r.Attempts != 6 || r.Next != "2026-12-08T13:00:00Z" || r.LastError != "HTTP 404" {
		t.Fatalf("capped: %+v", r)
	}

	// The 20th failed attempt is the last.
	st.DB.Exec(`UPDATE outbox SET attempts = 19, next_attempt_at = ?`, start.Format(time.RFC3339))
	w.RunOnce(ctx)
	if r := readRow(t, st); r.Attempts != 20 || r.Delivered.Valid {
		t.Fatalf("20th: %+v", r)
	}
	now = start.Add(24 * time.Hour)
	w.RunOnce(ctx)
	if n := len(got()); n != 2 {
		t.Fatalf("given-up row was retried: %d requests", n)
	}
}

func TestWorker_NetworkErrorRecorded(t *testing.T) {
	st := newStoreWithOrder(t)
	srv, _ := receiver(t)
	url := srv.URL
	srv.Close()
	w := &outbox.Worker{Store: st, URL: url, Secret: secret, HTTP: &http.Client{Timeout: time.Second},
		Now: func() time.Time { return start }}
	w.RunOnce(context.Background())
	if r := readRow(t, st); r.Attempts != 1 || r.LastError == "" || r.Next != "2026-12-08T12:02:00Z" {
		t.Fatalf("%+v", r)
	}
}

func TestWorker_RunStopsOnCancel(t *testing.T) {
	st := newStoreWithOrder(t)
	srv, got := receiver(t)
	w := &outbox.Worker{Store: st, URL: srv.URL, Secret: secret, HTTP: srv.Client(), Interval: 10 * time.Millisecond,
		Now: func() time.Time { return start }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(got()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if len(got()) != 1 || !readRow(t, st).Delivered.Valid {
		t.Fatalf("not delivered by Run")
	}
}
