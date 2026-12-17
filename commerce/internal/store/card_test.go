package store_test

import (
	"context"
	"testing"

	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"
)

var goodCPay = payments.Settings{Provider: "cpay", Mode: payments.ModeTest, MerchantID: "m1", MerchantName: "Shop"}

func cardStore(t *testing.T) *store.Store {
	t.Helper()
	st := newStore(t)
	st.Cipher = payments.NewCipher("0123456789abcdef0123456789abcdef")
	return st
}

func TestCardConfig_NotReadyReasons(t *testing.T) {
	ctx := context.Background()
	secret := payments.Secret{"checksum_key": "k"}
	cases := []struct {
		name     string
		set      payments.Settings
		secret   payments.Secret
		currency string
		mock     bool
		url      string
		want     string
	}{
		{"no provider", payments.Settings{}, nil, "", false, "", "no_provider"},
		{"invalid settings", payments.Settings{Provider: "cpay", Mode: payments.ModeTest}, secret, "", false, "", "invalid_settings"},
		{"no secret", goodCPay, nil, "", false, "", "no_secret"},
		{"currency", goodCPay, secret, "EUR", false, "", "currency_unsupported"},
		{"mock disabled", payments.Settings{Provider: "cpay", Mode: payments.ModeMock, MerchantID: "m", MerchantName: "n"}, secret, "", false, "", "mock_disabled"},
		{"ready", goodCPay, secret, "", false, "", ""},
		{"prod loopback", payments.Settings{Provider: "cpay", Mode: payments.ModeProd, MerchantID: "m1", MerchantName: "Shop", CheckoutURL: "https://bank.example/pay"}, secret, "", false, "http://127.0.0.1:8080", "public_url"},
		{"prod private https", payments.Settings{Provider: "cpay", Mode: payments.ModeProd, MerchantID: "m1", MerchantName: "Shop", CheckoutURL: "https://bank.example/pay"}, secret, "", false, "https://192.168.1.5", "public_url"},
		{"prod public https", payments.Settings{Provider: "cpay", Mode: payments.ModeProd, MerchantID: "m1", MerchantName: "Shop", CheckoutURL: "https://bank.example/pay"}, secret, "", false, "https://shop.example", ""},
		{"test loopback", goodCPay, secret, "", false, "http://127.0.0.1:8080", ""},
		{"mock allowed", payments.Settings{Provider: "cpay", Mode: payments.ModeMock, MerchantID: "m", MerchantName: "n"}, secret, "", true, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := cardStore(t)
			st.MockAllowed = tc.mock
			st.PublicURL = tc.url
			if tc.currency != "" {
				if _, err := st.DB.Exec(`UPDATE settings SET value = ? WHERE key = 'currency'`, tc.currency); err != nil {
					t.Fatal(err)
				}
			}
			if err := st.SaveCardConfig(ctx, true, tc.set, 30, tc.secret); err != nil {
				t.Fatal(err)
			}
			cfg, err := st.CardConfig(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.NotReadyReason != tc.want || cfg.Ready != (tc.want == "") {
				t.Fatalf("got ready=%v reason=%q, want %q", cfg.Ready, cfg.NotReadyReason, tc.want)
			}
			set, _ := st.Settings(ctx)
			if set.CardReady != cfg.Ready {
				t.Fatalf("Settings.CardReady = %v", set.CardReady)
			}
		})
	}
}

func TestCardConfig_SecretRotation(t *testing.T) {
	ctx := context.Background()
	st := cardStore(t)
	if err := st.SaveCardConfig(ctx, true, goodCPay, 30, payments.Secret{"checksum_key": "k"}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := st.CardConfig(ctx); !cfg.Ready {
		t.Fatalf("not ready: %+v", cfg)
	}
	st.Cipher = payments.NewCipher("another-secret-another-secret-0000")
	cfg, err := st.CardConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.SecretSet || !cfg.SecretUnreadable || cfg.Ready || cfg.NotReadyReason != "secret_unreadable" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestSaveCardConfig_BlankSecretKeepsStored(t *testing.T) {
	ctx := context.Background()
	st := cardStore(t)
	if err := st.SaveCardConfig(ctx, true, goodCPay, 30, payments.Secret{"checksum_key": "k1"}); err != nil {
		t.Fatal(err)
	}
	for _, blank := range []payments.Secret{nil, {"checksum_key": ""}} {
		if err := st.SaveCardConfig(ctx, true, goodCPay, 45, blank); err != nil {
			t.Fatal(err)
		}
		sec, err := st.CardSecret(ctx, "cpay", payments.ModeTest)
		if err != nil || sec["checksum_key"] != "k1" {
			t.Fatalf("secret = %v, err %v", sec, err)
		}
	}
	cfg, _ := st.CardConfig(ctx)
	if cfg.WindowMinutes != 45 || !cfg.Ready {
		t.Fatalf("cfg = %+v", cfg)
	}
	if err := st.SaveCardConfig(ctx, true, goodCPay, 45, payments.Secret{"checksum_key": "k2"}); err != nil {
		t.Fatal(err)
	}
	if sec, _ := st.CardSecret(ctx, "cpay", payments.ModeTest); sec["checksum_key"] != "k2" {
		t.Fatalf("secret = %v", sec)
	}
}

func TestPaymentMethods_CardForBookingCart(t *testing.T) {
	s := store.ShopSettings{CODEnabled: true, CardEnabled: true, CardReady: true}
	if got := s.PaymentMethods(); len(got) != 2 || got[1] != store.PaymentMethodCard {
		t.Fatalf("methods = %v", got)
	}
	if got := s.MethodsFor(true); len(got) != 1 || got[0] != store.PaymentMethodCard {
		t.Fatalf("booking methods = %v", got)
	}
	s.CardReady = false
	if got := s.PaymentMethods(); len(got) != 1 {
		t.Fatalf("not ready methods = %v", got)
	}
}
