package outbox

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"folio-commerce/internal/store"
)

// EventsPath is Folio's webhook receiver, relative to FOLIO_URL.
const EventsPath = "/api/v1/internal/commerce/events"

const (
	defaultInterval = 2 * time.Second
	batchSize       = 50
	maxBackoff      = 60 * time.Minute
	maxErrorLen     = 500
)

// Worker polls the outbox and POSTs each due event to Folio. A 2xx marks the
// row delivered; anything else counts as a failed attempt and schedules the
// next one min(2^attempts, 60) minutes later, up to
// store.MaxDeliveryAttempts.
type Worker struct {
	Store  *store.Store
	URL    string // FOLIO_URL; EventsPath is appended
	Secret string
	HTTP   *http.Client
	// Now is the clock (nil: time.Now); Interval is the poll period (0: 2 s).
	Now      func() time.Time
	Interval time.Duration
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Run polls until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = defaultInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		w.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOnce delivers every row that is due now.
func (w *Worker) RunOnce(ctx context.Context) {
	rows, err := w.Store.DueEvents(ctx, w.now(), batchSize)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("outbox: load due events: %v", err)
		}
		return
	}
	for _, r := range rows {
		if ctx.Err() != nil {
			return
		}
		w.deliver(ctx, r)
	}
}

// Backoff is the wait after the attempts-th failed delivery.
func Backoff(attempts int) time.Duration {
	if attempts >= 6 { // 2^6 minutes already exceeds the cap
		return maxBackoff
	}
	return time.Duration(1<<max(attempts, 0)) * time.Minute
}

func (w *Worker) deliver(ctx context.Context, r store.OutboxRow) {
	at := w.now()
	reason := w.post(ctx, r.Payload, at.Unix())
	if reason == "" {
		if err := w.Store.MarkDelivered(ctx, r.ID, at); err != nil {
			log.Printf("outbox: mark %s delivered: %v", r.ID, err)
		}
		return
	}
	if ctx.Err() != nil {
		return // shutting down: not the receiver's fault, don't count it
	}
	attempts := r.Attempts + 1
	if len(reason) > maxErrorLen {
		reason = reason[:maxErrorLen]
	}
	if attempts >= store.MaxDeliveryAttempts {
		log.Printf("outbox: giving up on event %s after %d attempts: %s", r.ID, attempts, reason)
	} else {
		log.Printf("outbox: event %s attempt %d failed: %s", r.ID, attempts, reason)
	}
	if err := w.Store.MarkFailed(ctx, r.ID, attempts, at.Add(Backoff(attempts)), reason); err != nil {
		log.Printf("outbox: mark %s failed: %v", r.ID, err)
	}
}

// post sends one signed event and returns "" on a 2xx, else why it failed.
func (w *Worker) post(ctx context.Context, body []byte, ts int64) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(w.URL, "/")+EventsPath,
		bytes.NewReader(body))
	if err != nil {
		return err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Folio-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-Folio-Signature", Sign(w.Secret, ts, body))
	client := w.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err.Error()
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return ""
}
