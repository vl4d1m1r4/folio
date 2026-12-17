package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"folio-commerce/internal/payments"
)

// ErrAmountMismatch means a verified callback's amount or currency differs
// from its attempt's.
var ErrAmountMismatch = errors.New("payment amount or currency does not match the attempt")

// AttemptByReference returns the payment attempt with the reference, or
// ErrNotFound.
func (s *Store) AttemptByReference(ctx context.Context, ref string) (Attempt, error) {
	return loadAttempt(ctx, s.DB, ref)
}

func loadAttempt(ctx context.Context, q rowsQueryer, ref string) (Attempt, error) {
	var a Attempt
	err := q.QueryRowContext(ctx, `SELECT id, order_id, provider, mode, reference, status, bank_ref,
		amount_minor, currency, created_at FROM payment_attempts WHERE reference = ?`, ref).Scan(
		&a.ID, &a.OrderID, &a.Provider, &a.Mode, &a.Reference, &a.Status, &a.BankRef,
		&a.AmountMinor, &a.Currency, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Attempt{}, ErrNotFound
	}
	return a, err
}

// ApplyPaymentResult records a verified gateway result in one write
// transaction and returns the attempt's order. An unknown reference is
// ErrNotFound; an amount or currency other than the attempt's is
// ErrAmountMismatch. An attempt already successful is left as it is. A
// success marks the attempt successful with its bank reference and pays the
// order as MarkPaid does (a cancelled order, replaced or swept, takes the
// late-payment path; an order already paid only records the attempt). A
// failed or unresolved result updates a pending attempt only (failed also an
// unresolved one).
func (s *Store) ApplyPaymentResult(ctx context.Context, r payments.Result, at time.Time) (Order, error) {
	return s.applyPaymentResult(ctx, r, at, false)
}

// applyPaymentResult is ApplyPaymentResult. With inTime (a status query of
// an order not yet cancelled: the bank took the money while the order was
// payable), a success pays the order even past its pay_by.
func (s *Store) applyPaymentResult(ctx context.Context, r payments.Result, at time.Time, inTime bool) (Order, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback()
	a, err := loadAttempt(ctx, tx, r.Reference)
	if err != nil {
		return Order{}, err
	}
	if r.AmountMinor != a.AmountMinor || r.Currency != a.Currency {
		return Order{}, ErrAmountMismatch
	}
	ts := utcString(at)
	if a.Status != "success" {
		switch r.Status {
		case payments.StatusSuccess:
			if _, err := tx.ExecContext(ctx, `UPDATE payment_attempts SET status = 'success', bank_ref = ?,
				updated_at = ? WHERE id = ?`, r.BankRef, ts, a.ID); err != nil {
				return Order{}, err
			}
			o, err := markPaidTx(ctx, tx, a.OrderID, at, inTime)
			if err != nil {
				return Order{}, err
			}
			return o, tx.Commit()
		case payments.StatusFailed:
			if _, err := tx.ExecContext(ctx, `UPDATE payment_attempts SET status = 'failed', updated_at = ?
				WHERE id = ? AND status IN ('pending', 'unresolved')`, ts, a.ID); err != nil {
				return Order{}, err
			}
		case payments.StatusUnresolved:
			if _, err := tx.ExecContext(ctx, `UPDATE payment_attempts SET status = 'unresolved', updated_at = ?
				WHERE id = ? AND status = 'pending'`, ts, a.ID); err != nil {
				return Order{}, err
			}
		}
	}
	o, err := loadOrder(ctx, tx, `id = ?`, a.OrderID)
	if err != nil {
		return Order{}, err
	}
	return o, tx.Commit()
}

// AttemptCredentials returns the settings and secret to verify a callback of
// attempt a with: the provider and mode recorded on the attempt (the admin
// may have switched since) and the stored secret of that pair. The merchant
// fields come from the current settings when they are for the same provider.
func (s *Store) AttemptCredentials(ctx context.Context, a Attempt) (payments.Settings, payments.Secret, error) {
	cfg, err := s.CardConfig(ctx)
	if err != nil {
		return payments.Settings{}, nil, err
	}
	set := payments.Settings{Provider: a.Provider, Mode: payments.Mode(a.Mode)}
	if cfg.Settings.Provider == a.Provider {
		set.MerchantID, set.MerchantName = cfg.Settings.MerchantID, cfg.Settings.MerchantName
		if cfg.Settings.Mode == set.Mode {
			set.CheckoutURL = cfg.Settings.CheckoutURL
		}
	}
	sec, err := s.CardSecret(ctx, a.Provider, set.Mode)
	if err != nil {
		return payments.Settings{}, nil, err
	}
	return set, sec, nil
}
