// Package commerce is Folio's client for the commerce service's internal API.
// It must not import the commerce module; the catalog payload is duplicated in
// commerce/internal/store/catalog.go and pinned by the tests on both sides.
package commerce

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// CatalogVariant is one variant of the catalog payload.
type CatalogVariant struct {
	VariantID      int64             `json:"variant_id"`
	SKU            string            `json:"sku"`
	Titles         map[string]string `json:"titles"`
	PriceMinor     int64             `json:"price_minor"`
	SalePriceMinor *int64            `json:"sale_price_minor"`
	VATRateBP      int               `json:"vat_rate_bp"`
	Enabled        bool              `json:"enabled"`
	// PublishedAt is the product's publish time as RFC3339 UTC, nil for a
	// draft. Commerce decides at read time whether it has passed.
	PublishedAt *string `json:"published_at"`
}

// CatalogProduct is a product with all of its variants.
type CatalogProduct struct {
	ProductID int64            `json:"product_id"`
	Variants  []CatalogVariant `json:"variants"`
	// Booking is set for bookable (appointment) products.
	Booking *CatalogBooking `json:"booking,omitempty"`
}

// CatalogBookingCalendar links a bookable product to a commerce calendar.
// Active is false while the calendar's staff profile is inactive.
type CatalogBookingCalendar struct {
	CalendarID int64 `json:"calendar_id"`
	FeeMinor   int64 `json:"fee_minor"`
	Active     bool  `json:"active"`
}

// CatalogBooking is a product's booking settings; Calendars keep display order.
type CatalogBooking struct {
	DurationMin    int                      `json:"duration_min"`
	IntervalMin    int                      `json:"interval_min"`
	BufferAfterMin int                      `json:"buffer_after_min"`
	ChoosePerson   bool                     `json:"choose_person"`
	Calendars      []CatalogBookingCalendar `json:"calendars"`
}

// Client calls commerce's /internal/* API with the shared bearer secret.
type Client struct {
	BaseURL *url.URL
	Secret  string
	HTTP    *http.Client
}

// UnreachableError means the request got no HTTP response (refused, timed out).
type UnreachableError struct{ Err error }

func (e *UnreachableError) Error() string { return "the shop service is unreachable" }
func (e *UnreachableError) Unwrap() error { return e.Err }

// NewClient returns a client with a 5 s timeout.
func NewClient(base *url.URL, secret string) *Client {
	return &Client{BaseURL: base, Secret: secret, HTTP: &http.Client{Timeout: 5 * time.Second}}
}

// normalize makes nil slices and maps encode as [] and {} rather than null.
func normalize(p CatalogProduct) CatalogProduct {
	vs := make([]CatalogVariant, len(p.Variants))
	for i, v := range p.Variants {
		if v.Titles == nil {
			v.Titles = map[string]string{}
		}
		vs[i] = v
	}
	p.Variants = vs
	if p.Booking != nil && p.Booking.Calendars == nil {
		b := *p.Booking
		b.Calendars = []CatalogBookingCalendar{}
		p.Booking = &b
	}
	return p
}

// PutProduct replaces one product's variants in the commerce catalog.
func (c *Client) PutProduct(ctx context.Context, p CatalogProduct) error {
	return c.do(ctx, http.MethodPut, "/internal/catalog/products/"+strconv.FormatInt(p.ProductID, 10), normalize(p))
}

// DeleteProduct removes a product from the commerce catalog.
func (c *Client) DeleteProduct(ctx context.Context, productID int64) error {
	return c.do(ctx, http.MethodDelete, "/internal/catalog/products/"+strconv.FormatInt(productID, 10), nil)
}

// PutCatalog replaces the whole commerce catalog and its currency.
func (c *Client) PutCatalog(ctx context.Context, currency string, products []CatalogProduct) error {
	ps := make([]CatalogProduct, len(products))
	for i, p := range products {
		ps[i] = normalize(p)
	}
	return c.do(ctx, http.MethodPut, "/internal/catalog", struct {
		Currency string           `json:"currency"`
		Products []CatalogProduct `json:"products"`
	}{currency, ps})
}

// APIError is a non-2xx answer from commerce. Code and Message come from
// commerce's {"error","code"} body; Field is set for invalid_field answers.
type APIError struct {
	Status  int
	Code    string
	Message string
	Field   string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("commerce service error (HTTP %d): %s", e.Status, e.Message)
	}
	return fmt.Sprintf("commerce service error (HTTP %d)", e.Status)
}

func (c *Client) do(ctx context.Context, method, path string, body any) error {
	return c.doJSON(ctx, method, path, body, nil)
}

// doJSON sends body as JSON and decodes a 2xx answer into out (when out is
// not nil). A non-2xx answer is an *APIError; no answer is an
// *UnreachableError.
func (c *Client) doJSON(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	u := *c.BaseURL
	u.Path = strings.TrimSuffix(u.Path, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// The transport error names the internal URL; keep it out of the
		// admin-facing message and log it instead.
		log.Printf("commerce: %s %s: %v", method, path, err)
		return &UnreachableError{Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 2 {
		if out == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			return nil
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
			return fmt.Errorf("commerce: %s %s: decode response: %w", method, path, err)
		}
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var e struct {
		Error string `json:"error"`
		Code  string `json:"code"`
		Field string `json:"field"`
	}
	_ = json.Unmarshal(raw, &e)
	return &APIError{Status: resp.StatusCode, Code: e.Code, Message: e.Error, Field: e.Field}
}
