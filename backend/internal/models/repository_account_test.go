package models_test

import (
	"context"
	"testing"
	"time"

	"folio/internal/models"
)

func newAccountRepo(t *testing.T) (*models.Repository, int64) {
	t.Helper()
	database := openTestDB(t)
	res, err := database.Exec(`INSERT INTO admin_users (username, password_hash) VALUES ('admin', 'h')`)
	if err != nil {
		t.Fatalf("insert admin: %v", err)
	}
	id, _ := res.LastInsertId()
	return models.NewRepository(database), id
}

func TestAdvanceTOTPStep(t *testing.T) {
	repo, id := newAccountRepo(t)
	ctx := context.Background()
	for _, c := range []struct {
		step int64
		want bool
	}{{100, true}, {100, false}, {99, false}, {101, true}} {
		got, err := repo.AdvanceTOTPStep(ctx, id, c.step)
		if err != nil || got != c.want {
			t.Fatalf("step %d: got %v err %v, want %v", c.step, got, err, c.want)
		}
	}
}

func TestRecoveryCodesSingleUse(t *testing.T) {
	repo, id := newAccountRepo(t)
	ctx := context.Background()
	if err := repo.EnableAdminTOTP(ctx, id, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.UseRecoveryCode(ctx, id, "a"); err != nil || !ok {
		t.Fatalf("first use: %v %v", ok, err)
	}
	if ok, err := repo.UseRecoveryCode(ctx, id, "a"); err != nil || ok {
		t.Fatalf("second use: %v %v", ok, err)
	}
	if n, err := repo.CountRecoveryCodes(ctx, id); err != nil || n != 1 {
		t.Fatalf("count: %d %v", n, err)
	}
}

func TestDisableAdminTOTPClears(t *testing.T) {
	repo, id := newAccountRepo(t)
	ctx := context.Background()
	if err := repo.SetAdminTOTPPending(ctx, id, "SECRET"); err != nil {
		t.Fatal(err)
	}
	u, _ := repo.GetAdminByID(ctx, id)
	if u.TOTPSecret != "SECRET" || u.TOTPEnabled {
		t.Fatalf("pending state wrong: %+v", u)
	}
	if err := repo.EnableAdminTOTP(ctx, id, []string{"a"}); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := repo.DisableAdminTOTP(ctx, id, cutoff); err != nil {
		t.Fatal(err)
	}
	u, _ = repo.GetAdminByID(ctx, id)
	if u.TOTPSecret != "" || u.TOTPEnabled || u.TOTPLastStep != 0 {
		t.Fatalf("not cleared: %+v", u)
	}
	if n, _ := repo.CountRecoveryCodes(ctx, id); n != 0 {
		t.Fatalf("count %d", n)
	}
	if u.SessionsValidAfter == nil || !u.SessionsValidAfter.Equal(cutoff) {
		t.Fatalf("cutoff %v", u.SessionsValidAfter)
	}
}

func TestUpdateAdminPasswordSetsCutoff(t *testing.T) {
	repo, id := newAccountRepo(t)
	ctx := context.Background()
	at := time.Date(2026, 5, 6, 7, 8, 9, 987654321, time.UTC)
	if err := repo.UpdateAdminPassword(ctx, id, "newhash", at); err != nil {
		t.Fatal(err)
	}
	exists, cutoff, err := repo.AdminSessionCutoff(ctx, "admin")
	if err != nil || !exists || cutoff == nil {
		t.Fatalf("exists=%v cutoff=%v err=%v", exists, cutoff, err)
	}
	if !cutoff.Equal(at.Truncate(time.Second)) {
		t.Fatalf("cutoff %v want %v", cutoff, at.Truncate(time.Second))
	}
	u, _ := repo.GetAdminByID(ctx, id)
	if u.PasswordHash != "newhash" {
		t.Fatalf("hash %q", u.PasswordHash)
	}
}

func TestAdminSessionCutoffUnknownUser(t *testing.T) {
	repo, _ := newAccountRepo(t)
	exists, cutoff, err := repo.AdminSessionCutoff(context.Background(), "nobody")
	if err != nil || exists || cutoff != nil {
		t.Fatalf("exists=%v cutoff=%v err=%v", exists, cutoff, err)
	}
	if u, err := repo.GetAdminByID(context.Background(), 9999); u != nil || err != nil {
		t.Fatalf("GetAdminByID unknown: %v %v", u, err)
	}
}

func TestEnableReplacesOldCodes(t *testing.T) {
	repo, id := newAccountRepo(t)
	ctx := context.Background()
	_ = repo.EnableAdminTOTP(ctx, id, []string{"a", "b"})
	if err := repo.EnableAdminTOTP(ctx, id, []string{"c"}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := repo.UseRecoveryCode(ctx, id, "a"); ok {
		t.Fatal("old code still valid")
	}
	if ok, _ := repo.UseRecoveryCode(ctx, id, "c"); !ok {
		t.Fatal("new code invalid")
	}
}
