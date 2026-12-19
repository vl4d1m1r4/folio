package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// MaxLineQty is the largest quantity of one variant in a cart.
const MaxLineQty = 99

var (
	// ErrUnavailable means the variant is missing, disabled or unpublished.
	ErrUnavailable = errors.New("variant unavailable")
	// ErrInvalidQuantity means a quantity outside 1..MaxLineQty.
	ErrInvalidQuantity = errors.New("invalid quantity")
	// ErrNotInCart means the cart has no line for the variant.
	ErrNotInCart = errors.New("not in cart")
	// ErrBookingRequired means an ordinary add of a bookable product's
	// variant: such a product goes in the cart only as a held slot.
	ErrBookingRequired = errors.New("product needs a booking")
)

// InsufficientStockError reports a tracked variant that cannot cover the
// requested quantity.
type InsufficientStockError struct {
	VariantID int64
	Available int64
}

func (e *InsufficientStockError) Error() string {
	return fmt.Sprintf("insufficient stock: %d available", e.Available)
}

// HashToken is the SHA-256 hex of a cart token; only this is stored.
func HashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// NewCartToken returns 32 random bytes, base64url without padding.
func NewCartToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CartByToken returns the id of the cart for a cookie token, or ErrNotFound.
func (s *Store) CartByToken(ctx context.Context, token string) (int64, error) {
	if token == "" {
		return 0, ErrNotFound
	}
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM carts WHERE token_hash = ?`, HashToken(token)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// createCart inserts an empty cart and returns its id and new token.
func createCart(ctx context.Context, x execer, at time.Time) (int64, string, error) {
	token, err := NewCartToken()
	if err != nil {
		return 0, "", err
	}
	ts := at.UTC().Format(time.RFC3339)
	res, err := x.ExecContext(ctx, `INSERT INTO carts (token_hash, created_at, updated_at) VALUES (?, ?, ?)`,
		HashToken(token), ts, ts)
	if err != nil {
		return 0, "", err
	}
	id, err := res.LastInsertId()
	return id, token, err
}

// Currency returns the shop currency (the schema seeds MKD).
func (s *Store) Currency(ctx context.Context) (string, error) {
	var c string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'currency'`).Scan(&c)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && c == "") {
		return "MKD", nil
	}
	return c, err
}

// VariantState is a variant's live price and availability.
type VariantState struct {
	InCatalog      bool
	ProductID      int64
	SKU            string
	Titles         map[string]string
	PriceMinor     int64 // regular price
	UnitPriceMinor int64 // sale price when set, else regular
	VATRateBP      int
	Sellable       bool // enabled and published at the clock time
	Tracked        bool
	Stock          int64 // on_hand - reserved, never negative; meaningful when Tracked
}

// Available reports whether the variant can be bought right now: sellable
// and, when tracked, in stock.
func (v VariantState) Available() bool {
	return v.InCatalog && v.Sellable && (!v.Tracked || v.Stock > 0)
}

// MaxQty is the most that can be bought, or nil when stock is not tracked.
func (v VariantState) MaxQty() *int64 {
	if !v.Tracked {
		return nil
	}
	n := v.Stock
	return &n
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const variantStateSQL = `SELECT cv.product_id, cv.sku, cv.titles, cv.price_minor, cv.sale_price_minor,
	cv.vat_rate_bp, cv.enabled, cv.published_at,
	COALESCE(st.track_stock, 0), COALESCE(st.on_hand, 0), COALESCE(st.reserved, 0)
	FROM catalog_variants cv LEFT JOIN stock st ON st.variant_id = cv.variant_id
	WHERE cv.variant_id = ?`

// VariantStateByID returns the live state of a variant; a variant missing
// from the catalog has InCatalog false.
func (s *Store) VariantStateByID(ctx context.Context, id int64, at time.Time) (VariantState, error) {
	return variantState(ctx, s.DB, id, at)
}

func variantState(ctx context.Context, q queryer, id int64, at time.Time) (VariantState, error) {
	var vs VariantState
	var v CatalogVariant
	var titles string
	var sale sql.NullInt64
	var onHand, reserved int64
	err := q.QueryRowContext(ctx, variantStateSQL, id).Scan(&vs.ProductID, &vs.SKU, &titles, &v.PriceMinor,
		&sale, &v.VATRateBP, &v.Enabled, &v.PublishedAt, &vs.Tracked, &onHand, &reserved)
	if errors.Is(err, sql.ErrNoRows) {
		return VariantState{}, nil
	}
	if err != nil {
		return VariantState{}, err
	}
	if err := json.Unmarshal([]byte(titles), &vs.Titles); err != nil {
		return VariantState{}, err
	}
	vs.InCatalog = true
	vs.PriceMinor = v.PriceMinor
	vs.VATRateBP = v.VATRateBP
	vs.UnitPriceMinor = v.PriceMinor
	if sale.Valid {
		vs.UnitPriceMinor = sale.Int64
	}
	vs.Sellable = Sellable(v, at)
	vs.Stock = max(onHand-reserved, 0)
	return vs, nil
}

// CartLine is one cart row joined with the variant's live state. A booking
// line (Booking set) has qty 1, and its UnitPriceMinor and PriceMinor include
// the calendar's current fee (Booking.FeeMinor).
type CartLine struct {
	LineID         int64
	VariantID      int64
	Qty            int
	SeenPriceMinor int64
	SeenAvailable  bool
	Booking        *LineBooking
	VariantState
}

// LineBooking is the appointment a booking line holds.
type LineBooking struct {
	AppointmentID, CalendarID int64
	ProductID                 int64
	Start, End                time.Time
	CalendarTZ, BuyerTZ       string
	DurationMin               int
	FeeMinor                  int64 // the link's current fee (the appointment's when unlinked)
	Status                    string
	ExpiresAt                 *time.Time
	Live                      bool // status held and not expired at the read time
}

// PickTitle returns the title in lang, else the "en" title, else the first
// non-empty title in key order.
func PickTitle(titles map[string]string, lang string) string {
	if t := titles[lang]; t != "" {
		return t
	}
	if t := titles["en"]; t != "" {
		return t
	}
	best, bestKey := "", ""
	for k, t := range titles {
		if t != "" && (bestKey == "" || k < bestKey) {
			best, bestKey = t, k
		}
	}
	return best
}

// CartLines returns the cart's lines in the order they were added.
func (s *Store) CartLines(ctx context.Context, cartID int64, at time.Time) ([]CartLine, error) {
	return cartLines(ctx, s.DB, cartID, at)
}

func cartLines(ctx context.Context, q rowsQueryer, cartID int64, at time.Time) ([]CartLine, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, variant_id, qty, seen_price_minor, seen_available, appointment_id
		FROM cart_items WHERE cart_id = ? ORDER BY added_at, id`, cartID)
	if err != nil {
		return nil, err
	}
	var lines []CartLine
	var appts []sql.NullInt64
	for rows.Next() {
		var l CartLine
		var appt sql.NullInt64
		if err := rows.Scan(&l.LineID, &l.VariantID, &l.Qty, &l.SeenPriceMinor, &l.SeenAvailable, &appt); err != nil {
			rows.Close()
			return nil, err
		}
		lines = append(lines, l)
		appts = append(appts, appt)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range lines {
		l := &lines[i]
		if l.VariantState, err = variantState(ctx, q, l.VariantID, at); err != nil {
			return nil, err
		}
		if !appts[i].Valid {
			continue
		}
		if l.Booking, err = lineBooking(ctx, q, appts[i].Int64, at); err != nil {
			return nil, err
		}
		// A booking line sells a time, not a unit: it is never stock-checked
		// or reserved, even when its variant tracks stock.
		l.Tracked, l.Stock = false, 0
		if err := applyLiveFee(ctx, q, l); err != nil {
			return nil, err
		}
		l.UnitPriceMinor += l.Booking.FeeMinor
		l.PriceMinor += l.Booking.FeeMinor
	}
	return lines, nil
}

// applyLiveFee prices a booking line with the calendar's current fee for the
// product, from the live catalog. When the product is no longer bookable or
// the calendar is not an active link of it, the line is not sellable and
// keeps the appointment's fee.
func applyLiveFee(ctx context.Context, q rowsQueryer, l *CartLine) error {
	if !l.InCatalog {
		return nil
	}
	b, err := productBookingTx(ctx, q, l.Booking.ProductID)
	if err != nil {
		return err
	}
	var link CatalogBookingCalendar
	ok := false
	if b != nil && l.ProductID == l.Booking.ProductID {
		link, ok = b.CalendarLink(l.Booking.CalendarID)
	}
	if !ok {
		l.Sellable = false
		return nil
	}
	l.Booking.FeeMinor = link.FeeMinor
	return nil
}

// lineBooking reads the appointment of a booking line.
func lineBooking(ctx context.Context, q queryer, id int64, at time.Time) (*LineBooking, error) {
	b := LineBooking{AppointmentID: id}
	var start, end string
	var expires sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT calendar_id, product_id, start_utc, end_utc, calendar_tz, buyer_tz,
		duration_min, fee_minor, status, hold_expires_at FROM appointments WHERE id = ?`, id).
		Scan(&b.CalendarID, &b.ProductID, &start, &end, &b.CalendarTZ, &b.BuyerTZ, &b.DurationMin, &b.FeeMinor,
			&b.Status, &expires); err != nil {
		return nil, err
	}
	var err1, err2 error
	b.Start, err1 = time.Parse(time.RFC3339, start)
	b.End, err2 = time.Parse(time.RFC3339, end)
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	b.Start, b.End = b.Start.UTC(), b.End.UTC()
	if expires.Valid {
		e, err := time.Parse(time.RFC3339, expires.String)
		if err != nil {
			return nil, err
		}
		e = e.UTC()
		b.ExpiresAt = &e
		b.Live = b.Status == "held" && e.After(at)
	}
	return &b, nil
}

// checkQty validates a wanted quantity against the variant state.
func checkQty(vs VariantState, qty int) error {
	if !vs.InCatalog || !vs.Sellable {
		return ErrUnavailable
	}
	if vs.Tracked && int64(qty) > vs.Stock {
		return &InsufficientStockError{Available: vs.Stock}
	}
	return nil
}

// AddToCart adds qty to the line (creating it) after checking sellability and
// stock for the resulting quantity. A cart that no longer exists (swept since
// its cookie was read) is ErrNotFound.
func (s *Store) AddToCart(ctx context.Context, cartID, variantID int64, qty int, at time.Time) error {
	if qty < 1 || qty > MaxLineQty {
		return ErrInvalidQuantity
	}
	return s.changeLine(ctx, cartID, variantID, at, addQty(qty))
}

// AddToNewCart creates a cart holding the first line, in one transaction, so a
// rejected add leaves no empty cart behind. It returns the cart id and token.
func (s *Store) AddToNewCart(ctx context.Context, variantID int64, qty int, at time.Time) (int64, string, error) {
	if qty < 1 || qty > MaxLineQty {
		return 0, "", ErrInvalidQuantity
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()
	id, token, err := createCart(ctx, tx, at)
	if err != nil {
		return 0, "", err
	}
	if err := changeLineTx(ctx, tx, id, variantID, at, addQty(qty)); err != nil {
		return 0, "", err
	}
	if err := tx.Commit(); err != nil {
		return 0, "", err
	}
	return id, token, nil
}

func addQty(qty int) func(int) (int, bool) {
	return func(cur int) (int, bool) { return cur + qty, true }
}

// SetCartQty sets the line's quantity; 0 removes it. A line that is not in
// the cart returns ErrNotInCart.
func (s *Store) SetCartQty(ctx context.Context, cartID, variantID int64, qty int, at time.Time) error {
	if qty < 0 || qty > MaxLineQty {
		return ErrInvalidQuantity
	}
	return s.changeLine(ctx, cartID, variantID, at, func(int) (int, bool) { return qty, false })
}

func (s *Store) changeLine(ctx context.Context, cartID, variantID int64, at time.Time, next func(cur int) (qty int, create bool)) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := changeLineTx(ctx, tx, cartID, variantID, at, next); err != nil {
		return err
	}
	return tx.Commit()
}

// changeLineTx changes the ordinary (non-booking) line of a variant; booking
// lines are only added by HoldSlot and removed by RemoveCartLine.
func changeLineTx(ctx context.Context, tx *sql.Tx, cartID, variantID int64, at time.Time, next func(cur int) (qty int, create bool)) error {
	cur := 0
	err := tx.QueryRowContext(ctx, `SELECT qty FROM cart_items
		WHERE cart_id = ? AND variant_id = ? AND appointment_id IS NULL`, cartID, variantID).Scan(&cur)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	qty, create := next(cur)
	if qty > MaxLineQty {
		return ErrInvalidQuantity
	}
	if qty == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items
			WHERE cart_id = ? AND variant_id = ? AND appointment_id IS NULL`, cartID, variantID); err != nil {
			return err
		}
		return touchCart(ctx, tx, cartID, at)
	}
	if !exists && !create {
		return ErrNotInCart
	}
	vs, err := variantState(ctx, tx, variantID, at)
	if err != nil {
		return err
	}
	if vs.InCatalog {
		if b, err := productBookingTx(ctx, tx, vs.ProductID); err != nil {
			return err
		} else if b != nil {
			return ErrBookingRequired
		}
	}
	if err := checkQty(vs, qty); err != nil {
		var ins *InsufficientStockError
		if errors.As(err, &ins) {
			ins.VariantID = variantID
		}
		return err
	}
	if exists {
		_, err = tx.ExecContext(ctx, `UPDATE cart_items SET qty = ?
			WHERE cart_id = ? AND variant_id = ? AND appointment_id IS NULL`, qty, cartID, variantID)
	} else {
		// The sweeper may have deleted the (empty) cart since the cookie was
		// looked up: report "no cart" rather than fail the foreign key.
		if ok, err := cartExists(ctx, tx, cartID); err != nil {
			return err
		} else if !ok {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO cart_items (cart_id, variant_id, qty, seen_price_minor, seen_available, added_at)
			VALUES (?, ?, ?, ?, 1, ?)`, cartID, variantID, qty, vs.UnitPriceMinor, at.UTC().Format(time.RFC3339))
	}
	if err != nil {
		return err
	}
	return touchCart(ctx, tx, cartID, at)
}

func touchCart(ctx context.Context, tx *sql.Tx, cartID int64, at time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE carts SET updated_at = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), cartID)
	return err
}

// MarkCartSeen records each line's current price and availability as seen, so
// a change is reported only once. Lines missing from the catalog keep their
// seen price.
func (s *Store) MarkCartSeen(ctx context.Context, cartID int64, lines []CartLine) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	n := 0
	for _, l := range lines {
		price := l.SeenPriceMinor
		if l.InCatalog {
			price = l.UnitPriceMinor
		}
		if price == l.SeenPriceMinor && l.Available() == l.SeenAvailable {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE cart_items SET seen_price_minor = ?, seen_available = ?
			WHERE cart_id = ? AND id = ?`, price, l.Available(), cartID, l.LineID); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return nil
	}
	return tx.Commit()
}

// cartExists reports whether cart id is still there.
func cartExists(ctx context.Context, q rowsQueryer, id int64) (bool, error) {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM carts WHERE id = ?`, id).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}
