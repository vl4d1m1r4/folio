package store_test

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"
)

var mockHalk = payments.Settings{Provider: "halk", Mode: payments.ModeMock, MerchantID: "m1", MerchantName: "Shop"}

// halkShop is a shop selling by card through the mock Halk gateway.
func halkShop(t *testing.T) *store.Store {
	t.Helper()
	st := newStore(t)
	seedShop(t, st, nil)
	st.Cipher = payments.NewCipher("0123456789abcdef0123456789abcdef")
	st.MockAllowed = true
	if err := st.SaveCardConfig(context.Background(), true, mockHalk, 30, payments.Secret{"store_key": "k"}); err != nil {
		t.Fatal(err)
	}
	return st
}

// fakeQuery makes every status query answer with status, or fail.
func fakeQuery(st *store.Store, status payments.Status, fail bool) *int {
	calls := 0
	st.StatusQuery = func(_ context.Context, a store.Attempt) (payments.Result, error) {
		calls++
		if fail {
			return payments.Result{}, errors.New("bank down")
		}
		return payments.Result{Reference: a.Reference, Status: status, AmountMinor: a.AmountMinor,
			Currency: a.Currency, BankRef: "Q1"}, nil
	}
	return &calls
}

func TestSweep_QueryApprovedPaysOrder(t *testing.T) {
	ctx := context.Background()
	st := halkShop(t)
	o, a, _ := cardOrder(t, st)
	calls := fakeQuery(st, payments.StatusSuccess, false)
	if _, n, err := st.ExpireBooking(ctx, clock.Add(31*time.Minute)); err != nil || n != 0 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	got, _ := st.OrderByID(ctx, o.ID)
	if *calls != 1 || got.PaidAt == nil || got.Status == store.StatusCancelled || attemptStatus(t, st, a.ID) != "success" {
		t.Fatalf("calls %d order %+v attempt %s", *calls, got, attemptStatus(t, st, a.ID))
	}
}

func TestSweep_QueryDeclinedCancels(t *testing.T) {
	ctx := context.Background()
	st := halkShop(t)
	o, a, _ := cardOrder(t, st)
	fakeQuery(st, payments.StatusFailed, false)
	if _, n, err := st.ExpireBooking(ctx, clock.Add(31*time.Minute)); err != nil || n != 1 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	got, _ := st.OrderByID(ctx, o.ID)
	if got.Status != store.StatusCancelled || attemptStatus(t, st, a.ID) != "failed" {
		t.Fatalf("order %+v attempt %s", got, attemptStatus(t, st, a.ID))
	}
}

func TestSweep_QueryErrorWaitsTwoHours(t *testing.T) {
	ctx := context.Background()
	st := halkShop(t)
	o, _, _ := cardOrder(t, st)
	fakeQuery(st, "", true)
	for _, after := range []time.Duration{31 * time.Minute, 30*time.Minute + 119*time.Minute} {
		if _, n, err := st.ExpireBooking(ctx, clock.Add(after)); err != nil || n != 0 {
			t.Fatalf("sweep at %v: %d %v", after, n, err)
		}
	}
	if got, _ := st.OrderByID(ctx, o.ID); got.Status == store.StatusCancelled {
		t.Fatal("cancelled before pay_by + 2h")
	}
	if _, n, err := st.ExpireBooking(ctx, clock.Add(30*time.Minute+2*time.Hour)); err != nil || n != 1 {
		t.Fatalf("late sweep: %d %v", n, err)
	}
	if got, _ := st.OrderByID(ctx, o.ID); got.Status != store.StatusCancelled {
		t.Fatalf("order %+v", got)
	}
}

func TestSweep_NoQuerierCancelsAsBefore(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30) // mock cPay: no status query
	o, _, _ := cardOrder(t, st)
	if _, n, err := st.ExpireBooking(ctx, clock.Add(31*time.Minute)); err != nil || n != 1 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	if got, _ := st.OrderByID(ctx, o.ID); got.Status != store.StatusCancelled {
		t.Fatalf("order %+v", got)
	}
	if _, err := st.CheckPayment(ctx, o.ID, clock); !errors.Is(err, store.ErrQueryUnsupported) {
		t.Fatalf("check: %v", err)
	}
}

func TestHalkTestModeWithoutAPICredentialsIsUnsupported(t *testing.T) {
	ctx := context.Background()
	st := halkShop(t)
	o, a, _ := cardOrder(t, st)
	if _, err := st.QueryAttempt(ctx, a); err != nil {
		t.Fatalf("mock query: %v", err)
	}
	live := mockHalk
	live.Mode = payments.ModeTest
	if err := st.SaveCardConfig(ctx, true, live, 30, payments.Secret{"store_key": "k"}); err != nil {
		t.Fatal(err)
	}
	st.DB.Exec(`UPDATE payment_attempts SET mode = 'test' WHERE id = ?`, a.ID)
	a.Mode = "test"
	if _, err := st.QueryAttempt(ctx, a); !errors.Is(err, store.ErrQueryUnsupported) {
		t.Fatalf("query: %v", err)
	}
	if _, err := st.CheckPayment(ctx, o.ID, clock); !errors.Is(err, store.ErrQueryUnsupported) {
		t.Fatalf("check: %v", err)
	}
}

// The buyer approves on the mock page but never comes back: the recorded
// outcome is found by the sweeper's query.
func TestMockApprovedWithoutReturn_SweepPays(t *testing.T) {
	ctx := context.Background()
	st := halkShop(t)
	o, a, _ := cardOrder(t, st)
	if err := st.RecordMockOutcome(ctx, a.Reference, true); err != nil {
		t.Fatal(err)
	}
	if _, n, err := st.ExpireBooking(ctx, clock.Add(31*time.Minute)); err != nil || n != 0 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	if got, _ := st.OrderByID(ctx, o.ID); got.PaidAt == nil || got.Status == store.StatusCancelled {
		t.Fatalf("order %+v", got)
	}
}

func TestMockNoChoice_SweepCancels(t *testing.T) {
	ctx := context.Background()
	st := halkShop(t)
	o, _, _ := cardOrder(t, st)
	if _, n, err := st.ExpireBooking(ctx, clock.Add(31*time.Minute)); err != nil || n != 1 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	if got, _ := st.OrderByID(ctx, o.ID); got.Status != store.StatusCancelled {
		t.Fatalf("order %+v", got)
	}
}

func TestCheckPayment_MockApprovedPays(t *testing.T) {
	ctx := context.Background()
	st := halkShop(t)
	o, a, _ := cardOrder(t, st)
	got, err := st.CheckPayment(ctx, o.ID, clock.Add(time.Minute))
	if err != nil || got.PaidAt != nil {
		t.Fatalf("before approval: %+v %v", got, err)
	}
	// The no-choice answer is a decline: the attempt is failed.
	if attemptStatus(t, st, a.ID) != "failed" {
		t.Fatalf("attempt %s", attemptStatus(t, st, a.ID))
	}
	if err := st.RecordMockOutcome(ctx, a.Reference, true); err != nil {
		t.Fatal(err)
	}
	// A failed attempt is queried again by the admin's check.
	got, err = st.CheckPayment(ctx, o.ID, clock.Add(2*time.Minute))
	if err != nil || got.PaidAt == nil || attemptStatus(t, st, a.ID) != "success" {
		t.Fatalf("after approval: %+v %v %s", got, err, attemptStatus(t, st, a.ID))
	}
}

func TestReconcileUnresolved(t *testing.T) {
	ctx := context.Background()
	st := halkShop(t)
	o, a, _ := cardOrder(t, st)
	st.DB.Exec(`UPDATE payment_attempts SET status = 'unresolved' WHERE id = ?`, a.ID)
	calls := fakeQuery(st, payments.StatusSuccess, false)
	if n, err := st.ReconcileUnresolved(ctx, clock.Add(8*24*time.Hour)); err != nil || n != 0 || *calls != 0 {
		t.Fatalf("old attempt: %d %v calls %d", n, err, *calls)
	}
	if n, err := st.ReconcileUnresolved(ctx, clock.Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("reconcile: %d %v", n, err)
	}
	if got, _ := st.OrderByID(ctx, o.ID); got.PaidAt == nil {
		t.Fatalf("order %+v", got)
	}
}

func TestSaveCardConfig_MergesSecretFields(t *testing.T) {
	ctx := context.Background()
	st := cardStore(t)
	set := payments.Settings{Provider: "halk", Mode: payments.ModeTest, MerchantID: "m", MerchantName: "n"}
	if err := st.SaveCardConfig(ctx, true, set, 30, payments.Secret{"store_key": "k1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCardConfig(ctx, true, set, 30, payments.Secret{"store_key": "", "api_username": "u", "api_password": "p"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCardConfig(ctx, true, set, 30, payments.Secret{"api_password": "p2"}); err != nil {
		t.Fatal(err)
	}
	sec, err := st.CardSecret(ctx, "halk", payments.ModeTest)
	if err != nil || sec["store_key"] != "k1" || sec["api_username"] != "u" || sec["api_password"] != "p2" {
		t.Fatalf("secret = %v, %v", sec, err)
	}
}

// A failing query is logged once per attempt per hour, with the bank's words.
func TestSweep_QueryErrorLogThrottled(t *testing.T) {
	ctx := context.Background()
	st := halkShop(t)
	cardOrder(t, st)
	st.StatusQuery = func(context.Context, store.Attempt) (payments.Result, error) {
		return payments.Result{}, &payments.QueryError{ErrMsg: "Strange answer", ProcReturnCode: "99"}
	}
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for m := 31; m < 31+59; m++ {
		st.ExpireBooking(ctx, clock.Add(time.Duration(m)*time.Minute))
	}
	if n := strings.Count(buf.String(), "status query of attempt"); n != 1 || !strings.Contains(buf.String(), "Strange answer") {
		t.Fatalf("%d logs: %s", n, buf.String())
	}
	st.ExpireBooking(ctx, clock.Add(91*time.Minute))
	if n := strings.Count(buf.String(), "status query of attempt"); n != 2 {
		t.Fatalf("%d logs after an hour", n)
	}
}
