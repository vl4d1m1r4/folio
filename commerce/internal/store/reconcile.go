package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"folio-commerce/internal/payments"
)

// ErrQueryUnsupported means a payment's provider cannot ask the bank for its
// status: it has no status query, or no API credentials for it.
var ErrQueryUnsupported = errors.New("the payment provider cannot query the payment status")

// ErrQueryFailed means every status query of an order failed.
var ErrQueryFailed = errors.New("the bank did not answer the status query")

// queryTimeout bounds one status query.
const queryTimeout = 10 * time.Second

// expiryGrace is how long past pay_by an order whose status query keeps
// failing (or stays unresolved) is kept before it is cancelled anyway: long
// enough to ride out a short bank outage, short enough not to hold stock
// and appointments for long.
const expiryGrace = 2 * time.Hour

// queryLogEvery is how often a failing query of one attempt is logged.
const queryLogEvery = time.Hour

var (
	queryLogMu   sync.Mutex
	queryLogLast = map[int64]time.Time{}
)

// logQueryError logs a failed status query of attempt id at most once per
// queryLogEvery. err carries the bank's ErrMsg and ProcReturnCode, never
// credentials.
func logQueryError(id int64, now time.Time, err error) {
	queryLogMu.Lock()
	last, seen := queryLogLast[id]
	if seen && now.Sub(last) < queryLogEvery && now.Sub(last) >= 0 {
		queryLogMu.Unlock()
		return
	}
	queryLogLast[id] = now
	queryLogMu.Unlock()
	log.Printf("payments: status query of attempt %d: %v", id, err)
}

// unresolvedMaxAge is how old an unresolved attempt the periodic pass still
// queries.
const unresolvedMaxAge = 7 * 24 * time.Hour

// RecordMockOutcome stores the choice made on the mock gateway page for the
// mock attempt ref, so a later status query finds it even when the buyer's
// return never arrives.
func (s *Store) RecordMockOutcome(ctx context.Context, ref string, approved bool) error {
	outcome := "declined"
	if approved {
		outcome = "approved"
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE payment_attempts SET mock_outcome = ?
		WHERE reference = ? AND mode = ?`, outcome, ref, string(payments.ModeMock))
	return err
}

// QueryAttempt asks the bank for the state of attempt a, with the provider,
// mode and credentials recorded for it, in at most queryTimeout. A mock
// attempt is answered from its recorded mock outcome. It fails with
// ErrQueryUnsupported when the provider has no status query or no API
// credentials. It writes nothing.
func (s *Store) QueryAttempt(ctx context.Context, a Attempt) (payments.Result, error) {
	prov, ok := payments.Get(a.Provider)
	if !ok {
		return payments.Result{}, ErrQueryUnsupported
	}
	q, ok := prov.(payments.StatusQuerier)
	if !ok {
		return payments.Result{}, ErrQueryUnsupported
	}
	if a.Mode == string(payments.ModeMock) && !s.MockAllowed {
		return payments.Result{}, ErrQueryUnsupported
	}
	set, sec, err := s.AttemptCredentials(ctx, a)
	if errors.Is(err, sql.ErrNoRows) {
		return payments.Result{}, ErrQueryUnsupported
	}
	if err != nil {
		return payments.Result{}, err
	}
	if a.Provider == "halk" && !payments.HalkQueryConfigured(set, sec) {
		return payments.Result{}, ErrQueryUnsupported
	}
	if s.StatusQuery != nil {
		return s.StatusQuery(ctx, a)
	}
	issued := payments.Checkout{Reference: a.Reference, AmountMinor: a.AmountMinor, Currency: a.Currency}
	if a.Mode == string(payments.ModeMock) {
		var outcome string
		if err := s.DB.QueryRowContext(ctx, `SELECT mock_outcome FROM payment_attempts WHERE id = ?`, a.ID).Scan(&outcome); err != nil {
			return payments.Result{}, err
		}
		return payments.MockQueryResult(issued, outcome), nil
	}
	qctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	res, err := q.QueryStatus(qctx, set, sec, issued)
	if errors.Is(err, payments.ErrNotConfigured) {
		return payments.Result{}, ErrQueryUnsupported
	}
	return res, err
}

// StatusQueryReady reports whether payments made with set can be queried
// with the bank with the stored credentials.
func (s *Store) StatusQueryReady(ctx context.Context, set payments.Settings) bool {
	prov, ok := payments.Get(set.Provider)
	if !ok {
		return false
	}
	if _, ok := prov.(payments.StatusQuerier); !ok {
		return false
	}
	sec, err := s.CardSecret(ctx, set.Provider, set.Mode)
	if err != nil {
		return false
	}
	return set.Provider != "halk" || payments.HalkQueryConfigured(set, sec)
}

// attemptsWhere lists the attempts of the query's filter, oldest first.
func (s *Store) attemptsWhere(ctx context.Context, where string, args ...any) ([]Attempt, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, order_id, provider, mode, reference, status, bank_ref,
		amount_minor, currency, created_at FROM payment_attempts WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Attempt
	for rows.Next() {
		var a Attempt
		if err := rows.Scan(&a.ID, &a.OrderID, &a.Provider, &a.Mode, &a.Reference, &a.Status, &a.BankRef,
			&a.AmountMinor, &a.Currency, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// CheckPayment asks the bank about every attempt of the order that is not
// successful and records each answer as a callback would
// (ApplyPaymentResult). It returns the order afterwards. It fails with
// ErrNotFound, with ErrQueryUnsupported when no attempt can be queried, and
// with ErrQueryFailed when every query failed.
func (s *Store) CheckPayment(ctx context.Context, orderID int64, now time.Time) (Order, error) {
	o, err := s.OrderByID(ctx, orderID)
	if err != nil {
		return Order{}, err
	}
	atts, err := s.attemptsWhere(ctx, `order_id = ? AND status <> 'success'`, orderID)
	if err != nil {
		return Order{}, err
	}
	queried, answered := 0, 0
	var errs []error
	for _, a := range atts {
		res, err := s.QueryAttempt(ctx, a)
		if errors.Is(err, ErrQueryUnsupported) {
			continue
		}
		queried++
		if err == nil {
			_, err = s.applyPaymentResult(ctx, res, now, true)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("attempt %d: %w", a.ID, err))
			continue
		}
		answered++
	}
	if queried == 0 {
		return Order{}, ErrQueryUnsupported
	}
	if answered == 0 {
		return Order{}, fmt.Errorf("%w: %v", ErrQueryFailed, errors.Join(errs...))
	}
	return s.OrderByID(ctx, o.ID)
}

// reconcileBeforeExpiry asks the bank about the open (pending or
// unresolved) attempts of card order id, which is due for cancellation, and
// records the answers. It reports whether the order may be cancelled now:
// not when it was paid, nor while a query fails or stays unresolved, until
// pay_by + expiryGrace. Queries run outside any write transaction.
func (s *Store) reconcileBeforeExpiry(ctx context.Context, id int64, now time.Time) (bool, error) {
	var method string
	var payBy sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT payment_method, pay_by FROM orders WHERE id = ?`, id).Scan(&method, &payBy); err != nil {
		return false, err
	}
	if method != PaymentMethodCard {
		return true, nil
	}
	atts, err := s.attemptsWhere(ctx, `order_id = ? AND status IN ('pending', 'unresolved')`, id)
	if err != nil {
		return false, err
	}
	open := false
	for _, a := range atts {
		res, err := s.QueryAttempt(ctx, a)
		if errors.Is(err, ErrQueryUnsupported) {
			continue
		}
		if err == nil {
			var o Order
			o, err = s.applyPaymentResult(ctx, res, now, true)
			if err == nil && o.PaidAt != nil {
				return false, nil
			}
			if err == nil && res.Status == payments.StatusFailed {
				continue
			}
		}
		if err != nil {
			logQueryError(a.ID, now, err)
		}
		open = true
	}
	if !open {
		return true, nil
	}
	deadline, err := time.Parse(time.RFC3339, payBy.String)
	if err != nil || now.Before(deadline.Add(expiryGrace)) {
		return false, nil
	}
	log.Printf("payments: order %d: payment status still unknown 2 hours after pay_by; cancelling", id)
	return true, nil
}

// ReconcileUnresolved asks the bank about the unresolved attempts younger
// than unresolvedMaxAge and records the answers. It returns how many were
// answered; failures are logged and joined.
func (s *Store) ReconcileUnresolved(ctx context.Context, now time.Time) (int, error) {
	atts, err := s.attemptsWhere(ctx, `status = 'unresolved' AND created_at >= ?`, utcString(now.Add(-unresolvedMaxAge)))
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, a := range atts {
		if ctx.Err() != nil {
			return n, ctx.Err()
		}
		res, err := s.QueryAttempt(ctx, a)
		if errors.Is(err, ErrQueryUnsupported) {
			continue
		}
		if err == nil {
			_, err = s.applyPaymentResult(ctx, res, now, true)
		}
		if err != nil {
			logQueryError(a.ID, now, err)
			errs = append(errs, fmt.Errorf("attempt %d: %w", a.ID, err))
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}
